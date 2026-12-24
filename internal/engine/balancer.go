package engine

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"faster-net/internal/nics"
)

// VPNManager connects outbound flows through a secure VPN tunnel over an assigned adapter.
type VPNManager interface {
	IsActive() bool
	SetActive(bool)
	Killswitch() bool
	StatusSummary() string
	State() string // off, waiting, working or failing
	DialTCP(ctx context.Context, sl *Slot, f Family, host string, port int) (net.Conn, error)
	ListenUDP(ctx context.Context, sl *Slot, f Family, targetAddr net.Addr) (net.PacketConn, error)
}

// Balancer dials outbound flows through the Scheduler. Front-ends (SOCKS5 now, TUN later)
// only call DialTCP and Relay, so the balancing logic lives in one place.
type Balancer struct {
	S              *Scheduler
	ConnectTimeout time.Duration
	FailCooldown   time.Duration
	v6mode         atomic.Int32
	VPN            VPNManager
	Bypass         *BypassRuleManager

	games        atomic.Pointer[GameTunnel] // see games.go
	udpBlocked   atomic.Int64               // when matches last needed the tunnel, in Unix seconds
	phoneBlocked atomic.Int64               // when a USB phone last turned out to be blocked too
}

func (b *Balancer) SetVPN(v VPNManager) { b.VPN = v }
func (b *Balancer) GetVPN() VPNManager  { return b.VPN }

// V6Mode decides what happens to IPv6 flows entering the TUN.
type V6Mode int32

const (
	// V6Auto balances IPv6 only when every adapter has it. When adapters differ, IPv6 flows are
	// refused so apps fall back to IPv4, which spreads over all adapters. (Apps that prefer IPv6
	// would otherwise funnel onto the few adapters that have it.)
	V6Auto V6Mode = iota
	// V6On always allows IPv6, balanced across the adapters that have it.
	V6On
	// V6Off refuses IPv6 entirely.
	V6Off
)

func ParseV6Mode(s string) (V6Mode, bool) {
	switch s {
	case "auto":
		return V6Auto, true
	case "on":
		return V6On, true
	case "off":
		return V6Off, true
	}
	return V6Auto, false
}

func (b *Balancer) SetV6Mode(m V6Mode) { b.v6mode.Store(int32(m)) }
func (b *Balancer) V6Mode() V6Mode     { return V6Mode(b.v6mode.Load()) }

// V6Allowed is consulted for every new IPv6 flow.
func (b *Balancer) V6Allowed() bool {
	switch b.V6Mode() {
	case V6Off:
		return false
	case V6On:
		return b.S.V6Usable()
	}
	return b.S.V6CoversAll()
}

// V6State describes the current IPv6 behaviour for `status` and the tray.
func (b *Balancer) V6State() string {
	switch b.V6Mode() {
	case V6Off:
		return "off (refused, apps use IPv4)"
	case V6On:
		return "on (balanced over the adapters that have IPv6)"
	}
	if b.S.V6CoversAll() {
		return "auto: balanced (every adapter has IPv6)"
	}
	return "auto: refused, apps fall back to IPv4 so every adapter is used (not every adapter has IPv6)"
}

func NewBalancer(s *Scheduler) *Balancer {
	return &Balancer{
		S:              s,
		ConnectTimeout: 6 * time.Second,
		FailCooldown:   3 * time.Second,
		Bypass:         NewBypassRuleManager(),
	}
}

// Windows socket error codes; the portable syscall.E* constants don't match them on Windows.
const (
	wsaeAddrNotAvail syscall.Errno = 10049
	wsaeNetDown      syscall.Errno = 10050
	wsaeNetUnreach   syscall.Errno = 10051
	wsaeTimedOut     syscall.Errno = 10060
	wsaeConnRefused  syscall.Errno = 10061
	wsaeHostUnreach  syscall.Errno = 10065
)

// SOCKS5 reply codes (also used as the generic failure reason).
const (
	repOK              = 0x00
	repFailure         = 0x01
	repNetUnreachable  = 0x03
	repHostUnreachable = 0x04
	repRefused         = 0x05
	repCmdUnsupported  = 0x07
	repAtypUnsupported = 0x08
)

type dialClass struct {
	rep      byte
	retry    bool // worth trying another NIC
	linkDown bool // this NIC itself is broken: sideline it
}

func classify(err error) dialClass {
	is := func(wsa, std syscall.Errno) bool { return errors.Is(err, wsa) || errors.Is(err, std) }
	var dns *net.DNSError
	var ne net.Error
	switch {
	case errors.As(err, &dns):
		return dialClass{rep: repHostUnreachable}
	case is(wsaeAddrNotAvail, syscall.EADDRNOTAVAIL), is(wsaeNetDown, syscall.ENETDOWN):
		return dialClass{rep: repNetUnreachable, retry: true, linkDown: true}
	case is(wsaeNetUnreach, syscall.ENETUNREACH):
		return dialClass{rep: repNetUnreachable, retry: true, linkDown: true}
	case is(wsaeHostUnreach, syscall.EHOSTUNREACH), is(wsaeTimedOut, syscall.ETIMEDOUT):
		return dialClass{rep: repHostUnreachable, retry: true}
	case is(wsaeConnRefused, syscall.ECONNREFUSED):
		return dialClass{rep: repRefused}
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return dialClass{rep: repHostUnreachable, retry: true}
	}
	return dialClass{rep: repFailure}
}

// IsGamePort returns true for ports used by Valorant, CS2 and some other games. Other apps can use them too.
func IsGamePort(port int) bool {
	// Riot Games / Valorant UDP gameplay
	if port >= 7000 && port <= 8000 {
		return true
	}
	// Riot Client / matchmaking / chat TCP
	if port == 2099 || port == 5222 || port == 5223 || (port >= 8393 && port <= 8400) || port == 8088 {
		return true
	}
	// Steam / CS2 / Dota 2
	if port >= 27000 && port <= 27100 {
		return true
	}
	// Call of Duty / Console
	if port >= 3074 && port <= 3076 {
		return true
	}
	// Vivox Voice Chat
	if port >= 6250 && port <= 6260 {
		return true
	}
	return false
}

// DialTCP connects to host:port over one NIC, failing over to the others on link-level errors.
// On success the caller owns the returned slot and must Relay or Release it.
// The slot is nil for a connection that goes around FasterNet the way the system picks.
func (b *Balancer) DialTCP(ctx context.Context, host string, port int) (net.Conn, *Slot, Family, error) {
	return b.dial(ctx, host, port, false)
}

// dial is DialTCP. captured says that the connection came out of the tunnel: then the system's own way
// leads straight back into it, so a connection that goes around FasterNet is pinned to the normal
// adapter instead, and there is always a slot.
func (b *Balancer) dial(ctx context.Context, host string, port int, captured bool) (net.Conn, *Slot, Family, error) {
	// The destination's family decides which NIC address is used; a host name stays IPv4.
	f, network := Fam4, "tcp4"
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		f, network = Fam6, "tcp6"
	}

	// Speedify Streaming Bypass & Local LAN Bypass:
	// If the host or port matches a bypass rule, dial directly out via OS routing table
	// without VPN tunnel encapsulation or NIC pinning.
	bypass := b.Bypass != nil && b.Bypass.Matches(host, port)
	if bypass && !captured {
		d := net.Dialer{
			Timeout:   b.ConnectTimeout,
			KeepAlive: 30 * time.Second,
		}
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			if tc, ok := conn.(*net.TCPConn); ok {
				_ = tc.SetNoDelay(true)
			}
			return conn, nil, f, nil
		}
	}
	tried := map[string]struct{}{}
	rep := byte(repFailure)
	var lastErr error = errors.New("no usable network adapter")
	if f == Fam6 {
		rep, lastErr = repNetUnreachable, errors.New("no usable IPv6 adapter")
	}
	for {
		var sl *Slot
		if bypass {
			sl = b.S.AcquireNormal(f, tried)
		} else if IsGamePort(port) {
			sl = b.S.AcquireGame(f, tried)
		}
		if sl == nil {
			sl = b.S.AcquireFor(f, tried)
		}
		if sl == nil {
			return nil, nil, f, &dialError{rep: rep, err: lastErr}
		}
		tried[sl.key] = struct{}{}
		var conn net.Conn
		var err error
		if b.VPN != nil && b.VPN.IsActive() && !bypass {
			conn, err = b.VPN.DialTCP(ctx, sl, f, host, port)
		} else {
			d := net.Dialer{
				LocalAddr: &net.TCPAddr{IP: sl.ip(f)},              // binding the source IP pins the flow to this NIC
				Control:   nics.ForceEgress(sl.Index(), f == Fam6), // and this forces egress even if the TUN's routes match
				Timeout:   b.ConnectTimeout,
				KeepAlive: b.S.keepAlive(sl),
			}
			conn, err = d.DialContext(ctx, network, net.JoinHostPort(host, strconv.Itoa(port)))
		}
		if err == nil {
			if tc, ok := conn.(*net.TCPConn); ok {
				_ = tc.SetNoDelay(true) // Disable Nagle: cuts loaded latency
			}
			return conn, sl, f, nil
		}
		b.S.ReleaseFor(sl, f)
		c := classify(err)
		if c.linkDown {
			b.S.Fail(sl, f, b.FailCooldown)
		} else if c.retry && ctx.Err() == nil { // not when the caller gave up: that says nothing about the link
			b.S.Suspect(sl, f)
		}
		rep, lastErr = c.rep, err
		if !c.retry || ctx.Err() != nil {
			return nil, nil, f, &dialError{rep: rep, err: err}
		}
	}
}

// ListenUDP opens a UDP socket pinned to one NIC (a UDP "flow" = the socket, so every datagram
// of that flow leaves the same way). UDP flows are short and numerous (DNS), so they don't hold
// a balancing slot: the pick still spreads them via the scheduler's tie-breaking. appPort is the
// application's own port, or 0 if it is not known.
func (b *Balancer) ListenUDP(ctx context.Context, f Family, appPort uint16) (net.PacketConn, error) {
	return b.ListenUDPTarget(ctx, f, nil, appPort)
}

// ListenUDPTarget is ListenUDP for a known destination: game ports go to the game link, and with a
// proxy in use the packets go through it.
func (b *Balancer) ListenUDPTarget(ctx context.Context, f Family, targetAddr net.Addr, appPort uint16) (net.PacketConn, error) {
	network := "udp4"
	if f == Fam6 {
		network = "udp6"
	}
	game, bypass := false, false
	if a, ok := targetAddr.(*net.UDPAddr); ok {
		game = IsGamePort(a.Port)
		bypass = b.Bypass != nil && b.Bypass.Matches(a.IP.String(), a.Port)
	}
	tried := map[string]struct{}{}
	var lastErr error = &net.OpError{Op: "dial", Net: network, Err: syscall.ENETUNREACH}
	for {
		var sl *Slot
		if bypass {
			sl = b.S.AcquireNormal(f, tried)
		} else if game {
			sl = b.S.AcquireGame(f, tried)
		}
		if sl == nil {
			sl = b.S.AcquireUDP(f, tried, appPort)
		}
		if sl == nil {
			return nil, lastErr
		}
		tried[sl.key] = struct{}{}

		var pc net.PacketConn
		var err error
		if b.VPN != nil && b.VPN.IsActive() && targetAddr != nil && !bypass {
			pc, err = b.VPN.ListenUDP(ctx, sl, f, targetAddr)
		} else {
			lc := net.ListenConfig{Control: nics.ForceEgress(sl.Index(), f == Fam6)}
			pc, err = lc.ListenPacket(ctx, network, net.JoinHostPort(sl.ip(f).String(), "0"))
		}
		b.S.ReleaseFor(sl, f)
		if err != nil {
			if classify(err).linkDown {
				b.S.Fail(sl, f, b.FailCooldown)
			}
			lastErr = err
			continue
		}
		out := &slotPacketConn{PacketConn: pc, sl: sl, fam: f, s: b.S, udp: b.S.trackUDP(sl, f, appPort)}
		if game && !bypass && f == Fam4 {
			return b.matchWays(out), nil
		}
		return out, nil
	}
}

type dialError struct {
	rep byte
	err error
}

func (e *dialError) Error() string { return e.err.Error() }
func (e *dialError) Unwrap() error { return e.err }

var bufPool = sync.Pool{New: func() any { b := make([]byte, 128<<10); return &b }}

// Relay copies both directions until both sides finish, counting bytes on the slot, then
// closes both conns and releases the slot. Half-close is honoured so request/response
// protocols that shut down their write side still receive the reply.
func Relay(client, upstream net.Conn, sl *Slot, f Family, s *Scheduler) {
	if sl == nil || s == nil {
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = io.Copy(upstream, client)
			if cw, ok := upstream.(interface{ CloseWrite() error }); ok {
				_ = cw.CloseWrite()
			} else {
				_ = upstream.Close()
			}
		}()
		_, _ = io.Copy(client, upstream)
		if cw, ok := client.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		} else {
			_ = client.Close()
		}
		wg.Wait()
		_ = client.Close()
		_ = upstream.Close()
		return
	}
	activity := s.track(sl, f)
	var wg sync.WaitGroup
	var once sync.Once
	release := func() {
		once.Do(func() {
			s.untrack(sl, f, activity)
			s.ReleaseFor(sl, f)
		})
	} // at the first half-close, see slotConn
	wg.Add(1)
	go func() {
		defer wg.Done()
		pump(upstream, client, &sl.bytesOut[f], sl, false, activity)
		release()
	}()
	pump(client, upstream, &sl.bytesIn[f], sl, true, activity)
	release()
	wg.Wait()
	client.Close()
	upstream.Close()
}

func pump(dst, src net.Conn, counter *atomic.Int64, sl *Slot, down bool, activity *flowActivity) {
	bp := bufPool.Get().(*[]byte)
	defer bufPool.Put(bp)
	buf := *bp
	for {
		n, err := src.Read(buf)
		if n > 0 {
			activity.bytes.Add(int64(n))
			counter.Add(int64(n))
			if _, werr := sl.writePaced(dst, buf[:n], down); werr != nil {
				dst.Close()
				src.Close()
				return
			}
		}
		if err != nil {
			if err == io.EOF {
				if cw, ok := dst.(interface{ CloseWrite() error }); ok {
					cw.CloseWrite()
				} else {
					dst.Close()
				}
			} else {
				dst.Close()
				src.Close()
			}
			return
		}
	}
}
