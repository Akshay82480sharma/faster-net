package vpn

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"faster-net/internal/engine"
	"faster-net/internal/logx"
	"faster-net/internal/nics"
)

// Manager orchestrates multi-WAN VPN egress and protection.
type Manager struct {
	mu     sync.RWMutex
	cfg    Config
	active atomic.Bool

	// Statistics
	activeTunnels   atomic.Int64
	bytesIn         atomic.Int64
	bytesOut        atomic.Int64
	handshakesOK    atomic.Int64
	handshakesFail  atomic.Int64
	okSince         atomic.Bool  // a connection has worked since the proxy was switched on or changed
	failStreak      atomic.Int64 // failures in a row since the last connection that worked
	lastConnectedAt time.Time
	lastError       string
}

// NewManager creates a new VPN manager with the given configuration.
func NewManager(cfg *Config) *Manager {
	m := &Manager{}
	if cfg != nil {
		m.cfg = *cfg
		if cfg.Enabled {
			m.active.Store(true)
		}
	} else {
		m.cfg = DefaultConfig()
	}
	return m
}

// IsActive reports whether VPN protection is currently enabled.
func (m *Manager) IsActive() bool {
	return m.active.Load()
}

// SetActive enables or disables VPN protection at runtime.
func (m *Manager) SetActive(on bool) {
	m.resetState()
	m.active.Store(on)
	m.mu.Lock()
	m.cfg.Enabled = on
	m.mu.Unlock()
	if on {
		logx.Printf("Proxy switched on (%s, %s, block traffic if it fails: %v)\n",
			m.Server(), m.Type(), m.Killswitch())
	} else {
		logx.Printf("Proxy switched off: traffic goes out directly\n")
	}
}

// UpdateConfig updates the VPN configuration safely at runtime.
func (m *Manager) UpdateConfig(cfg *Config) {
	if cfg == nil {
		return
	}
	m.mu.Lock()
	m.cfg = *cfg
	m.mu.Unlock()
	m.resetState()
	m.active.Store(cfg.Enabled)
	logx.Printf("Proxy changed (%s, %s, on: %v)\n",
		cfg.Type, cfg.Server, cfg.Enabled)
}

// GetConfig returns a copy of current configuration.
func (m *Manager) GetConfig() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}

func (m *Manager) Server() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.Server
}

func (m *Manager) Type() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.Type
}

func (m *Manager) Killswitch() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.Killswitch
}

func (m *Manager) DNS() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.cfg.DNS != "" {
		return m.cfg.DNS
	}
	return "1.1.1.1:53"
}

// What the proxy is really doing, judged by its own connections and not by its switch.
const (
	StateOff     = "off"
	StateWaiting = "waiting" // on, but no connection has gone through it yet
	StateWorking = "working"
	StateFailing = "failing"
)

// failuresToWorry is how many connections in a row must fail after one has worked: a single one often
// only means that the site at the other end is down.
const failuresToWorry = 3

func (m *Manager) resetState() {
	m.okSince.Store(false)
	m.failStreak.Store(0)
}

func (m *Manager) failed() {
	m.handshakesFail.Add(1)
	m.failStreak.Add(1)
}

// State returns one of the State constants.
func (m *Manager) State() string {
	fails := m.failStreak.Load()
	switch {
	case !m.IsActive():
		return StateOff
	case m.okSince.Load() && fails < failuresToWorry:
		return StateWorking
	case fails > 0:
		return StateFailing
	}
	return StateWaiting
}

// StatusSummary returns a human-readable one-line status string.
func (m *Manager) StatusSummary() string {
	state := m.State()
	if state == StateOff {
		return "Off (traffic goes out directly)"
	}
	word := map[string]string{
		StateWaiting: "On, not used yet",
		StateWorking: "Working",
		StateFailing: "Not connecting",
	}[state]
	m.mu.RLock()
	defer m.mu.RUnlock()
	onFail := "traffic is blocked if it fails"
	if !m.cfg.Killswitch {
		onFail = "some traffic may bypass it"
	}
	return fmt.Sprintf("%s [%s proxy %s, %s]", word, strings.ToUpper(m.cfg.Type), m.cfg.Server, onFail)
}

// DialTCP connects to targetHost:targetPort through the VPN, forced out of slot sl.
func (m *Manager) DialTCP(ctx context.Context, sl *engine.Slot, f engine.Family, targetHost string, targetPort int) (net.Conn, error) {
	m.mu.RLock()
	cfg := m.cfg
	m.mu.RUnlock()

	if cfg.Server == "" {
		return nil, errors.New("VPN server address not configured")
	}

	// 1. Dial the VPN server (pinned to slot sl, unless dialing local proxy on loopback)
	isLoopback := false
	if host, _, err := net.SplitHostPort(cfg.Server); err == nil {
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			isLoopback = true
		} else if strings.EqualFold(host, "localhost") {
			isLoopback = true
		}
	}

	var localAddr net.Addr
	idx := 0
	if !isLoopback && sl != nil {
		idx = sl.Index()
		if ip := sl.IP(f); ip != nil {
			localAddr = &net.TCPAddr{IP: ip}
		} else if sl.Index() > 0 {
			return nil, fmt.Errorf("adapter %s has no IP for %s", sl.Name, f)
		}
	}

	dialer := &net.Dialer{
		LocalAddr: localAddr,
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	if !isLoopback && idx > 0 {
		dialer.Control = nics.ForceEgress(idx, f == engine.Fam6)
	}

	rawConn, err := dialer.DialContext(ctx, "tcp", cfg.Server)
	if err != nil {
		m.failed()
		m.mu.Lock()
		m.lastError = fmt.Sprintf("connect to VPN %s via %s: %v", cfg.Server, sl.Name, err)
		m.mu.Unlock()
		return nil, fmt.Errorf("VPN endpoint %s unreachable via %s: %w", cfg.Server, sl.Name, err)
	}

	// 2. Perform TLS handshake if required (e.g. socks5s, https)
	var conn net.Conn = rawConn
	if cfg.TLS {
		serverHost, _, _ := net.SplitHostPort(cfg.Server)
		if serverHost == "" {
			serverHost = cfg.Server
		}
		tlsConfig := &tls.Config{
			ServerName:         serverHost,
			InsecureSkipVerify: cfg.InsecureSkipVerify,
			MinVersion:         tls.VersionTLS12,
		}
		tlsConn := tls.Client(rawConn, tlsConfig)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			rawConn.Close()
			m.failed()
			return nil, fmt.Errorf("VPN TLS handshake failed: %w", err)
		}
		conn = tlsConn
	}

	// 3. Perform tunnel handshake based on protocol type
	var tunneled net.Conn
	switch cfg.Type {
	case TypeSocks5, TypeSocks5TLS:
		tunneled, err = m.handshakeSocks5(ctx, conn, &cfg, targetHost, targetPort)
	case TypeHTTP, TypeHTTPS:
		tunneled, err = m.handshakeHTTP(ctx, conn, &cfg, targetHost, targetPort)
	case TypeWireGuard:
		// For WireGuard TCP encapsulation or proxy endpoint
		tunneled, err = m.handshakeSocks5(ctx, conn, &cfg, targetHost, targetPort)
	default:
		// Default to socks5
		tunneled, err = m.handshakeSocks5(ctx, conn, &cfg, targetHost, targetPort)
	}

	if err != nil {
		conn.Close()
		m.failed()
		m.mu.Lock()
		m.lastError = fmt.Sprintf("handshake with %s: %v", targetHost, err)
		m.mu.Unlock()
		return nil, fmt.Errorf("VPN tunnel handshake to %s:%d failed: %w", targetHost, targetPort, err)
	}

	m.handshakesOK.Add(1)
	m.okSince.Store(true)
	m.failStreak.Store(0)
	m.activeTunnels.Add(1)

	// Wrap in a tracking conn to update active tunnels and byte counters
	return &vpnConn{
		Conn: tunneled,
		mgr:  m,
	}, nil
}

// handshakeSocks5 implements the client side of RFC 1928 (SOCKS5).
func (m *Manager) handshakeSocks5(ctx context.Context, conn net.Conn, cfg *Config, targetHost string, targetPort int) (net.Conn, error) {
	// Methods negotiation
	hasAuth := cfg.Username != "" || cfg.Password != ""
	if hasAuth {
		if _, err := conn.Write([]byte{0x05, 0x02, 0x00, 0x02}); err != nil {
			return nil, err
		}
	} else {
		if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
			return nil, err
		}
	}

	var methodResp [2]byte
	if _, err := io.ReadFull(conn, methodResp[:]); err != nil {
		return nil, err
	}
	if methodResp[0] != 0x05 {
		return nil, fmt.Errorf("invalid socks5 version: %d", methodResp[0])
	}

	if methodResp[1] == 0x02 { // USERNAME/PASSWORD auth (RFC 1929)
		uLen := len(cfg.Username)
		pLen := len(cfg.Password)
		authBuf := make([]byte, 3+uLen+pLen)
		authBuf[0] = 0x01
		authBuf[1] = byte(uLen)
		copy(authBuf[2:], cfg.Username)
		authBuf[2+uLen] = byte(pLen)
		copy(authBuf[3+uLen:], cfg.Password)
		if _, err := conn.Write(authBuf); err != nil {
			return nil, err
		}
		var authResp [2]byte
		if _, err := io.ReadFull(conn, authResp[:]); err != nil {
			return nil, err
		}
		if authResp[1] != 0x00 {
			return nil, errors.New("SOCKS5 authentication failed")
		}
	} else if methodResp[1] != 0x00 {
		return nil, fmt.Errorf("SOCKS5 server refused auth method: %d", methodResp[1])
	}

	// Send CONNECT request
	var req []byte
	if ip := net.ParseIP(targetHost); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = make([]byte, 10)
			req[0] = 0x05
			req[1] = 0x01 // CONNECT
			req[2] = 0x00 // RSV
			req[3] = 0x01 // IPv4
			copy(req[4:8], ip4)
			binary.BigEndian.PutUint16(req[8:10], uint16(targetPort))
		} else {
			req = make([]byte, 22)
			req[0] = 0x05
			req[1] = 0x01 // CONNECT
			req[2] = 0x00 // RSV
			req[3] = 0x04 // IPv6
			copy(req[4:20], ip.To16())
			binary.BigEndian.PutUint16(req[20:22], uint16(targetPort))
		}
	} else {
		// Domain name
		hLen := len(targetHost)
		if hLen > 255 {
			return nil, fmt.Errorf("hostname too long: %s", targetHost)
		}
		req = make([]byte, 7+hLen)
		req[0] = 0x05
		req[1] = 0x01 // CONNECT
		req[2] = 0x00 // RSV
		req[3] = 0x03 // Domain
		req[4] = byte(hLen)
		copy(req[5:5+hLen], targetHost)
		binary.BigEndian.PutUint16(req[5+hLen:7+hLen], uint16(targetPort))
	}

	if _, err := conn.Write(req); err != nil {
		return nil, err
	}

	// Read reply
	var repHdr [4]byte
	if _, err := io.ReadFull(conn, repHdr[:]); err != nil {
		return nil, err
	}
	if repHdr[0] != 0x05 {
		return nil, fmt.Errorf("invalid socks reply version: %d", repHdr[0])
	}
	if repHdr[1] != 0x00 {
		return nil, fmt.Errorf("SOCKS5 connection rejected with code 0x%02x", repHdr[1])
	}

	// Discard bound address
	switch repHdr[3] {
	case 0x01: // IPv4 (4 bytes) + 2 bytes port
		var b [6]byte
		io.ReadFull(conn, b[:])
	case 0x03: // Domain
		var l [1]byte
		io.ReadFull(conn, l[:])
		rem := make([]byte, int(l[0])+2)
		io.ReadFull(conn, rem)
	case 0x04: // IPv6 (16 bytes) + 2 bytes port
		var b [18]byte
		io.ReadFull(conn, b[:])
	}

	return conn, nil
}

// handshakeHTTP implements HTTP CONNECT tunneling (RFC 2817 / 7231).
func (m *Manager) handshakeHTTP(ctx context.Context, conn net.Conn, cfg *Config, targetHost string, targetPort int) (net.Conn, error) {
	dst := net.JoinHostPort(targetHost, strconv.Itoa(targetPort))
	req := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: faster-net-vpn/2.0\r\n", dst, dst)
	if cfg.Username != "" || cfg.Password != "" {
		cred := base64.StdEncoding.EncodeToString([]byte(cfg.Username + ":" + cfg.Password))
		req += fmt.Sprintf("Proxy-Authorization: Basic %s\r\n", cred)
	}
	req += "\r\n"

	if _, err := conn.Write([]byte(req)); err != nil {
		return nil, err
	}

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("reading HTTP proxy response: %w", err)
	}
	if !strings.Contains(statusLine, " 200 ") {
		return nil, fmt.Errorf("HTTP proxy refused connection: %s", strings.TrimSpace(statusLine))
	}

	// Read headers until blank line
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(line) == "" {
			break
		}
	}

	// If buffered reader has unread bytes, wrap with reader
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) {
	return b.r.Read(p)
}

type vpnConn struct {
	net.Conn
	mgr  *Manager
	once sync.Once
}

func (c *vpnConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.mgr.bytesIn.Add(int64(n))
	}
	return n, err
}

func (c *vpnConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.mgr.bytesOut.Add(int64(n))
	}
	return n, err
}

func (c *vpnConn) Close() error {
	c.once.Do(func() {
		c.mgr.activeTunnels.Add(-1)
	})
	return c.Conn.Close()
}
