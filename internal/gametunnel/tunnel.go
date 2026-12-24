// Package gametunnel is a WireGuard client that runs inside FasterNet, for the few connections a network
// blocks. It has no adapter of its own: the engine hands it the connections that should use it, and its
// packets leave through the adapter the engine picks.
package gametunnel

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"

	"faster-net/internal/engine"
	"faster-net/internal/logx"
	"faster-net/internal/nics"
	"faster-net/internal/vpn"
)

// tryFor is how long one way into the tunnel gets to answer.
const tryFor = 4 * time.Second

// Tunnel starts on first use and starts again when the adapter changes.
type Tunnel struct {
	uapi  string // the keys, as the WireGuard library wants them
	local netip.Addr
	mtu   int
	host  string
	ports []int // tried in turn: networks often block some of them

	mu       sync.Mutex
	try      int // which of ports is in use
	via      string
	dev      *device.Device
	net      *netstack.Net
	lastOK   time.Time
	lastFail time.Time
	closed   bool
}

// New checks a WireGuard configuration and prepares a tunnel for it.
func New(c *vpn.WireGuardConfig) (*Tunnel, error) {
	private, err := hexKey(c.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("PrivateKey: %w", err)
	}
	public, err := hexKey(c.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("PublicKey: %w", err)
	}
	t := &Tunnel{mtu: c.MTU, uapi: "private_key=" + private + "\npublic_key=" + public + "\n"}
	if c.PresharedKey != "" {
		shared, err := hexKey(c.PresharedKey)
		if err != nil {
			return nil, fmt.Errorf("PresharedKey: %w", err)
		}
		t.uapi += "preshared_key=" + shared + "\n"
	}
	if t.mtu < 576 || t.mtu > 1500 {
		t.mtu = 1280
	}
	for _, a := range strings.Split(c.Address, ",") {
		a, _, _ = strings.Cut(strings.TrimSpace(a), "/")
		if ip, err := netip.ParseAddr(a); err == nil && ip.Is4() {
			t.local = ip
			break
		}
	}
	if !t.local.IsValid() {
		return nil, errors.New("Address: an IPv4 address is needed")
	}
	host, port, err := net.SplitHostPort(c.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("Endpoint: %w", err)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("Endpoint: %q is not a port", port)
	}
	t.host, t.ports = host, []int{n}
	if strings.HasSuffix(host, ".cloudflareclient.com") { // Cloudflare answers on these too
		for _, p := range []int{2408, 500, 1701, 4500} {
			if p != n {
				t.ports = append(t.ports, p)
			}
		}
	}
	return t, nil
}

func hexKey(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != 32 {
		return "", errors.New("not a WireGuard key") // without the text: it may be a secret
	}
	return hex.EncodeToString(b), nil
}

// State is what the tunnel's own connections show: waiting, working or failing.
func (t *Tunnel) State() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.lastOK.IsZero() && t.lastFail.IsZero():
		return "waiting"
	case t.lastOK.After(t.lastFail):
		return "working"
	}
	return "failing"
}

func (t *Tunnel) result(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err == nil {
		t.lastOK = time.Now()
	} else {
		t.lastFail = time.Now()
	}
}

// Close ends the tunnel and the connections in it.
func (t *Tunnel) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	t.down()
}

// down stops the device. The caller holds t.mu.
func (t *Tunnel) down() {
	if t.dev != nil {
		t.dev.Close()
		t.dev, t.net = nil, nil
	}
}

// up returns the running tunnel over sl, starting it if needed. try tells which attempt it belongs to.
func (t *Tunnel) up(ctx context.Context, sl *engine.Slot) (n *netstack.Net, try int, err error) {
	ip := sl.IP(engine.Fam4)
	if ip == nil {
		return nil, 0, fmt.Errorf("%s has no IPv4 address", sl.Name)
	}
	via := fmt.Sprint(sl.Name, sl.Index(), ip)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, 0, net.ErrClosed
	}
	if t.dev != nil && t.via == via {
		return t.net, t.try, nil
	}
	t.down()
	server, err := resolve(ctx, t.host, sl)
	if err != nil {
		return nil, t.try, fmt.Errorf("the tunnel's server %s was not found: %w", t.host, err)
	}
	tun, stack, err := netstack.CreateNetTUN([]netip.Addr{t.local}, nil, t.mtu)
	if err != nil {
		return nil, t.try, err
	}
	dev := device.NewDevice(tun, &bind{ip: ip, index: sl.Index()}, device.NewLogger(device.LogLevelSilent, ""))
	endpoint := netip.AddrPortFrom(server, uint16(t.ports[t.try%len(t.ports)]))
	if err := dev.IpcSet(t.uapi + "endpoint=" + endpoint.String() + "\nallowed_ip=0.0.0.0/0\npersistent_keepalive_interval=25\n"); err != nil {
		dev.Close()
		return nil, t.try, errors.New("the WireGuard settings were not accepted")
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return nil, t.try, err
	}
	logx.Printf("[games] tunnel over %s to %s\n", sl.Name, endpoint)
	t.dev, t.net, t.via = dev, stack, via
	return stack, t.try, nil
}

// next moves on to another port, unless somebody did so since attempt try or the tunnel does answer.
func (t *Tunnel) next(try int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.try != try || t.dev == nil {
		return
	}
	if s, err := t.dev.IpcGet(); err == nil {
		for line := range strings.SplitSeq(s, "\n") {
			if v, ok := strings.CutPrefix(line, "last_handshake_time_sec="); ok {
				if sec, _ := strconv.ParseInt(v, 10, 64); time.Since(time.Unix(sec, 0)) < 3*time.Minute {
					return // the tunnel is fine, so it is the far server that doesn't answer
				}
			}
		}
	}
	t.try++
	t.down()
}

// DialTCP opens a connection through the tunnel, which leaves over sl.
func (t *Tunnel) DialTCP(ctx context.Context, sl *engine.Slot, host string, port int) (net.Conn, error) {
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return nil, err
	}
	for range t.ports {
		var n *netstack.Net
		var try int
		if n, try, err = t.up(ctx, sl); err != nil {
			break
		}
		one, cancel := context.WithTimeout(ctx, tryFor)
		c, derr := n.DialContextTCPAddrPort(one, netip.AddrPortFrom(ip, uint16(port)))
		cancel()
		if derr == nil {
			t.result(nil)
			return c, nil
		}
		if err = derr; ctx.Err() != nil {
			break
		}
		t.next(try)
	}
	t.result(err)
	return nil, err
}

// ListenUDP opens a UDP socket inside the tunnel. Whether anything answers only shows later: see Answered.
func (t *Tunnel) ListenUDP(ctx context.Context, sl *engine.Slot) (net.PacketConn, error) {
	n, _, err := t.up(ctx, sl)
	if err != nil {
		t.result(err)
		return nil, err
	}
	return n.ListenUDPAddrPort(netip.AddrPortFrom(t.local, 0))
}

// Answered records that a UDP answer came back through the tunnel.
func (t *Tunnel) Answered() { t.result(nil) }

// resolve looks the tunnel's server up over the adapter itself, not through the tunnel or FasterNet's own.
func resolve(ctx context.Context, host string, sl *engine.Slot) (netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip, nil
	}
	d := net.Dialer{LocalAddr: &net.UDPAddr{IP: sl.IP(engine.Fam4)}, Control: nics.ForceEgress(sl.Index(), false), Timeout: 2 * time.Second}
	var last error
	for _, server := range []string{"1.1.1.1:53", "8.8.8.8:53", ""} {
		r := net.DefaultResolver // the last resort: whatever the system uses
		if server != "" {
			r = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) { return d.DialContext(ctx, "udp4", server) }}
		}
		one, cancel := context.WithTimeout(ctx, 3*time.Second)
		ips, err := r.LookupNetIP(one, "ip4", host)
		cancel()
		if err == nil && len(ips) > 0 {
			return ips[0].Unmap(), nil
		}
		last = err
	}
	return netip.Addr{}, last
}

// Load reads and checks a WireGuard file.
func Load(path string) (*Tunnel, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(string(b))
}

// Parse checks the text of a WireGuard file.
func Parse(conf string) (*Tunnel, error) {
	c, err := vpn.ParseWireGuard(conf)
	if err != nil {
		return nil, err
	}
	return New(c)
}
