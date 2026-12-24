package vpn

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"faster-net/internal/engine"
	"faster-net/internal/nics"
)

// ListenUDP provides a VPN-tunneled PacketConn for UDP flows (including DNS leak protection).
func (m *Manager) ListenUDP(ctx context.Context, sl *engine.Slot, f engine.Family, targetAddr net.Addr) (net.PacketConn, error) {
	_, portStr, _ := net.SplitHostPort(targetAddr.String())
	port, _ := strconv.Atoi(portStr)

	// If this is a DNS query (port 53), tunnel it via secure DNS over TCP through the VPN
	if port == 53 {
		return m.newSecureDNSPacketConn(ctx, sl, f, targetAddr)
	}

	m.mu.RLock()
	cfg := m.cfg
	m.mu.RUnlock()

	// Try SOCKS5 UDP Associate if protocol is socks5
	if cfg.Type == TypeSocks5 {
		pc, err := m.newSocks5UDPPacketConn(ctx, sl, f, &cfg)
		if err == nil {
			return pc, nil
		}
	}

	// If general UDP cannot be associated through the proxy:
	// If Killswitch is active: refuse so QUIC/browsers fall back to TCP instantly
	if m.Killswitch() {
		return nil, errors.New("VPN killswitch: general UDP not available over current proxy; refusing so app falls back to encrypted TCP")
	}

	// Fallback to pinned direct UDP if killswitch is off
	lc := net.ListenConfig{Control: nics.ForceEgress(sl.Index(), f == engine.Fam6)}
	return lc.ListenPacket(ctx, "udp4", net.JoinHostPort(sl.IP(f).String(), "0"))
}

// secureDNSPacketConn tunnels DNS queries over TCP through the VPN to prevent DNS leaks.
type secureDNSPacketConn struct {
	mgr       *Manager
	sl        *engine.Slot
	fam       engine.Family
	origDst   net.Addr
	readQueue chan dnsPacket
	closed    chan struct{}
	closeOnce sync.Once
	readDead  time.Time
}

type dnsPacket struct {
	data []byte
	addr net.Addr
}

func (m *Manager) newSecureDNSPacketConn(ctx context.Context, sl *engine.Slot, f engine.Family, origDst net.Addr) (net.PacketConn, error) {
	conn := &secureDNSPacketConn{
		mgr:       m,
		sl:        sl,
		fam:       f,
		origDst:   origDst,
		readQueue: make(chan dnsPacket, 16),
		closed:    make(chan struct{}),
	}
	return conn, nil
}

func (c *secureDNSPacketConn) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: c.sl.IP(c.fam), Port: 0}
}

func (c *secureDNSPacketConn) SetDeadline(t time.Time) error {
	c.readDead = t
	return nil
}

func (c *secureDNSPacketConn) SetReadDeadline(t time.Time) error {
	c.readDead = t
	return nil
}

func (c *secureDNSPacketConn) SetWriteDeadline(t time.Time) error {
	return nil
}

func (c *secureDNSPacketConn) Close() error {
	c.closeOnce.Do(func() {
		close(c.closed)
	})
	return nil
}

func (c *secureDNSPacketConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	select {
	case <-c.closed:
		return 0, net.ErrClosed
	default:
	}

	// Query secure DNS server over VPN tunnel
	dnsTarget := c.mgr.DNS()
	dnsHost, dnsPortStr, err := net.SplitHostPort(dnsTarget)
	if err != nil {
		dnsHost = dnsTarget
		dnsPortStr = "53"
	}
	dnsPort, _ := strconv.Atoi(dnsPortStr)
	if dnsPort == 0 {
		dnsPort = 53
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tcpConn, err := c.mgr.DialTCP(ctx, c.sl, c.fam, dnsHost, dnsPort)
	if err != nil {
		return 0, fmt.Errorf("dial secure DNS via VPN: %w", err)
	}
	defer tcpConn.Close()

	// RFC 1035 4.2.2: 2-byte length prefix + query
	lenBuf := make([]byte, 2+len(p))
	binary.BigEndian.PutUint16(lenBuf[0:2], uint16(len(p)))
	copy(lenBuf[2:], p)

	if _, err := tcpConn.Write(lenBuf); err != nil {
		return 0, err
	}

	// Read 2-byte response length
	var respLenBuf [2]byte
	if _, err := io.ReadFull(tcpConn, respLenBuf[:]); err != nil {
		return 0, err
	}
	respLen := binary.BigEndian.Uint16(respLenBuf[:])
	resp := make([]byte, respLen)
	if _, err := io.ReadFull(tcpConn, resp); err != nil {
		return 0, err
	}

	select {
	case c.readQueue <- dnsPacket{data: resp, addr: addr}:
	case <-c.closed:
		return 0, net.ErrClosed
	}

	return len(p), nil
}

func (c *secureDNSPacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	var timeout <-chan time.Time
	if !c.readDead.IsZero() {
		dur := time.Until(c.readDead)
		if dur <= 0 {
			return 0, nil, context.DeadlineExceeded
		}
		timeout = time.After(dur)
	}

	select {
	case <-c.closed:
		return 0, nil, net.ErrClosed
	case <-timeout:
		return 0, nil, context.DeadlineExceeded
	case pkt := <-c.readQueue:
		n := copy(p, pkt.data)
		return n, pkt.addr, nil
	}
}

// socks5UDPPacketConn manages UDP traffic via SOCKS5 UDP Associate.
type socks5UDPPacketConn struct {
	ctrlTCP   net.Conn
	relayUDP  net.PacketConn
	relayAddr *net.UDPAddr
	closed    chan struct{}
	closeOnce sync.Once
}

func (m *Manager) newSocks5UDPPacketConn(ctx context.Context, sl *engine.Slot, f engine.Family, cfg *Config) (*socks5UDPPacketConn, error) {
	isLoopback := false
	if host, _, err := net.SplitHostPort(cfg.Server); err == nil {
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			isLoopback = true
		} else if strings.EqualFold(host, "localhost") {
			isLoopback = true
		}
	}

	var localTCPAddr *net.TCPAddr
	idx := 0
	if !isLoopback && sl != nil {
		idx = sl.Index()
		if ip := sl.IP(f); ip != nil {
			localTCPAddr = &net.TCPAddr{IP: ip}
		}
	}

	dialer := &net.Dialer{
		LocalAddr: localTCPAddr,
		Timeout:   5 * time.Second,
	}
	if !isLoopback && idx > 0 {
		dialer.Control = nics.ForceEgress(idx, f == engine.Fam6)
	}
	tcpConn, err := dialer.DialContext(ctx, "tcp", cfg.Server)
	if err != nil {
		return nil, err
	}

	// SOCKS5 handshake
	if _, err := tcpConn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		tcpConn.Close()
		return nil, err
	}
	var mResp [2]byte
	if _, err := io.ReadFull(tcpConn, mResp[:]); err != nil || mResp[1] != 0x00 {
		tcpConn.Close()
		return nil, errors.New("SOCKS5 handshake failed for UDP associate")
	}

	// Send UDP ASSOCIATE request: CMD 0x03
	req := []byte{0x05, 0x03, 0x00, 0x01, 0, 0, 0, 0, 0, 0}
	if _, err := tcpConn.Write(req); err != nil {
		tcpConn.Close()
		return nil, err
	}

	var repHdr [4]byte
	if _, err := io.ReadFull(tcpConn, repHdr[:]); err != nil || repHdr[1] != 0x00 {
		tcpConn.Close()
		return nil, errors.New("SOCKS5 server refused UDP associate")
	}

	// Parse bound address
	var relayIP net.IP
	var relayPort int
	switch repHdr[3] {
	case 0x01: // IPv4
		var b [6]byte
		io.ReadFull(tcpConn, b[:])
		relayIP = net.IP(b[0:4])
		relayPort = int(binary.BigEndian.Uint16(b[4:6]))
	default:
		tcpConn.Close()
		return nil, errors.New("unsupported SOCKS5 UDP address type")
	}

	// If relay IP is 0.0.0.0, use the server's IP
	if relayIP.IsUnspecified() {
		srvHost, _, _ := net.SplitHostPort(cfg.Server)
		if ip := net.ParseIP(srvHost); ip != nil {
			relayIP = ip
		}
	}

	lc := net.ListenConfig{Control: nics.ForceEgress(sl.Index(), f == engine.Fam6)}
	udpConn, err := lc.ListenPacket(ctx, "udp4", net.JoinHostPort(sl.IP(f).String(), "0"))
	if err != nil {
		tcpConn.Close()
		return nil, err
	}

	return &socks5UDPPacketConn{
		ctrlTCP:   tcpConn,
		relayUDP:  udpConn,
		relayAddr: &net.UDPAddr{IP: relayIP, Port: relayPort},
		closed:    make(chan struct{}),
	}, nil
}

func (s *socks5UDPPacketConn) LocalAddr() net.Addr {
	return s.relayUDP.LocalAddr()
}

func (s *socks5UDPPacketConn) SetDeadline(t time.Time) error {
	return s.relayUDP.SetDeadline(t)
}

func (s *socks5UDPPacketConn) SetReadDeadline(t time.Time) error {
	return s.relayUDP.SetReadDeadline(t)
}

func (s *socks5UDPPacketConn) SetWriteDeadline(t time.Time) error {
	return s.relayUDP.SetWriteDeadline(t)
}

func (s *socks5UDPPacketConn) Close() error {
	s.closeOnce.Do(func() {
		close(s.closed)
		s.ctrlTCP.Close()
		s.relayUDP.Close()
	})
	return nil
}

func (s *socks5UDPPacketConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	// Encapsulate packet in SOCKS5 UDP request:
	// RSV(2) + FRAG(1) + ATYP(1) + DST.ADDR + DST.PORT + DATA
	udpAddr, err := net.ResolveUDPAddr("udp", addr.String())
	if err != nil {
		return 0, err
	}

	var buf []byte
	if ip4 := udpAddr.IP.To4(); ip4 != nil {
		buf = make([]byte, 10+len(p))
		buf[0] = 0x00
		buf[1] = 0x00
		buf[2] = 0x00 // No fragmentation
		buf[3] = 0x01 // IPv4
		copy(buf[4:8], ip4)
		binary.BigEndian.PutUint16(buf[8:10], uint16(udpAddr.Port))
		copy(buf[10:], p)
	} else {
		buf = make([]byte, 22+len(p))
		buf[0] = 0x00
		buf[1] = 0x00
		buf[2] = 0x00
		buf[3] = 0x04 // IPv6
		copy(buf[4:20], udpAddr.IP.To16())
		binary.BigEndian.PutUint16(buf[20:22], uint16(udpAddr.Port))
		copy(buf[22:], p)
	}

	_, err = s.relayUDP.WriteTo(buf, s.relayAddr)
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s *socks5UDPPacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	rawBuf := make([]byte, 65535)
	n, _, err := s.relayUDP.ReadFrom(rawBuf)
	if err != nil {
		return 0, nil, err
	}
	if n < 10 {
		return 0, nil, errors.New("SOCKS5 UDP packet too short")
	}

	// Strip SOCKS5 header
	var offset int
	var srcIP net.IP
	var srcPort int

	switch rawBuf[3] {
	case 0x01: // IPv4
		srcIP = net.IP(rawBuf[4:8])
		srcPort = int(binary.BigEndian.Uint16(rawBuf[8:10]))
		offset = 10
	case 0x04: // IPv6
		if n < 22 {
			return 0, nil, errors.New("SOCKS5 UDP IPv6 packet too short")
		}
		srcIP = net.IP(rawBuf[4:20])
		srcPort = int(binary.BigEndian.Uint16(rawBuf[20:22]))
		offset = 22
	default:
		return 0, nil, errors.New("unsupported address type in SOCKS5 UDP response")
	}

	copied := copy(p, rawBuf[offset:n])
	return copied, &net.UDPAddr{IP: srcIP, Port: srcPort}, nil
}
