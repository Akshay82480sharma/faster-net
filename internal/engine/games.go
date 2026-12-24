package engine

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Some networks (hostels, colleges, offices) block games. They usually read the site's name, which a
// secure connection sends in the open, and cut the connection. For the sites of a few games FasterNet
// can take another way: over a USB phone if there is one, or else through a tunnel. Only those
// connections do, so everything else keeps its speed.

// GameTunnel carries the connections of games that a network blocks. See internal/gametunnel.
type GameTunnel interface {
	DialTCP(ctx context.Context, sl *Slot, host string, port int) (net.Conn, error)
	ListenUDP(ctx context.Context, sl *Slot) (net.PacketConn, error)
	Answered() // a UDP answer came back through it
	State() string
	Close()
}

// gameSites are the sites of Riot's games and Steam, with everything below them.
var gameSites = []string{
	"riotgames.com", "pvp.net", "riotcdn.net", "playvalorant.com", "leagueoflegends.com",
	"steampowered.com", "steamcommunity.com", "steamserver.net",
}

func isGameSite(name string) bool {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	for _, s := range gameSites {
		if name == s || strings.HasSuffix(name, "."+s) {
			return true
		}
	}
	return false
}

// SetGameTunnel installs the tunnel for blocked games, or removes it with nil.
func (b *Balancer) SetGameTunnel(t GameTunnel) {
	var old *GameTunnel
	if t == nil {
		old = b.games.Swap(nil)
	} else {
		old = b.games.Swap(&t)
	}
	b.udpBlocked.Store(0)
	if old != nil {
		(*old).Close()
	}
}

// GameTunnel is the tunnel for blocked games, or nil.
func (b *Balancer) GameTunnel() GameTunnel {
	if t := b.games.Load(); t != nil {
		return *t
	}
	return nil
}

func (b *Balancer) gamesOn() bool {
	return b.games.Load() != nil && !(b.VPN != nil && b.VPN.IsActive()) // a proxy carries everything already
}

// DialCaptured opens a connection that came out of the tunnel adapter. Where the site's name decides the
// way, it waits for the client's first message, which carries the name.
func (b *Balancer) DialCaptured(ctx context.Context, host string, port int) (net.Conn, error) {
	named := port == 443 || port == 5223 || port == 2099 // web, and Riot's chat and login
	ip := net.ParseIP(host)
	if !named || ip == nil || ip.To4() == nil || !b.gamesOn() || (b.Bypass != nil && b.Bypass.Matches(host, port)) {
		return b.DialPinned(ctx, host, port)
	}
	return &namedConn{b: b, host: host, port: port, ready: make(chan struct{}), done: make(chan struct{})}, nil
}

// dialGameSite connects to a game's site: over a USB phone, through the tunnel, or as usual.
func (b *Balancer) dialGameSite(ctx context.Context, host string, port int) (net.Conn, error) {
	if sl := b.S.AcquireGame(Fam4, nil); sl != nil {
		if b.S.isUSBPhone(sl) { // its own line isn't blocked
			if c, err := b.dialOver(ctx, sl, host, port); err == nil {
				return c, nil
			}
		}
		b.S.ReleaseFor(sl, Fam4)
	}
	if t := b.GameTunnel(); t != nil {
		if sl := b.S.AcquireNormal(Fam4, nil); sl != nil {
			c, err := t.DialTCP(ctx, sl, host, port)
			b.S.ReleaseFor(sl, Fam4)
			if err == nil {
				return c, nil
			}
		}
	}
	return b.DialPinned(ctx, host, port)
}

const (
	namePatience = 2 * time.Second // for the rest of a first message that came in parts
	maxHello     = 16 << 10
	dialPatience = 20 * time.Second
)

// siteName reads the site's name from the start of a secure connection. known is false while more of it
// is needed.
func siteName(hello []byte) (name string, known bool) {
	if len(hello) == 0 {
		return "", false
	}
	if hello[0] != 22 { // not TLS
		return "", true
	}
	tls.Server(helloOnly{Reader: bytes.NewReader(hello)}, &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		name, known = h.ServerName, true
		return nil, errors.New("only the name is needed")
	}}).Handshake()
	return name, known || len(hello) > maxHello
}

type helloOnly struct {
	net.Conn
	*bytes.Reader
}

func (c helloOnly) Read(p []byte) (int, error)       { return c.Reader.Read(p) }
func (c helloOnly) Write(p []byte) (int, error)      { return len(p), nil }
func (c helloOnly) Close() error                     { return nil }
func (c helloOnly) SetDeadline(time.Time) error      { return nil }
func (c helloOnly) SetReadDeadline(time.Time) error  { return nil }
func (c helloOnly) SetWriteDeadline(time.Time) error { return nil }

// namedConn is a connection whose way is chosen once the client has named the site.
type namedConn struct {
	b    *Balancer
	host string
	port int

	mu       sync.Mutex // guards the fields below until ready is closed
	timer    *time.Timer
	hello    []byte
	started  bool
	readTill time.Time

	ready chan struct{} // closed once conn or err is set
	conn  net.Conn
	err   error

	once sync.Once
	done chan struct{}
}

// start connects, sends what the client said so far, and lets the readers and writers through.
func (c *namedConn) start(name string) {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return
	}
	c.started = true
	if c.timer != nil {
		c.timer.Stop()
	}
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), dialPatience)
	defer cancel()
	go func() {
		select {
		case <-c.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	var conn net.Conn
	var err error
	if isGameSite(name) {
		conn, err = c.b.dialGameSite(ctx, c.host, c.port)
	} else {
		conn, err = c.b.DialPinned(ctx, c.host, c.port)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil && len(c.hello) > 0 {
		_, err = conn.Write(c.hello)
	}
	select {
	case <-c.done:
		if err == nil {
			err = net.ErrClosed
		}
	default:
	}
	if err != nil && conn != nil {
		conn.Close()
		conn = nil
	}
	if conn != nil && !c.readTill.IsZero() {
		conn.SetReadDeadline(c.readTill)
	}
	c.conn, c.err, c.hello = conn, err, nil
	close(c.ready)
}

func (c *namedConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	if !c.started {
		c.hello = append(c.hello, p...)
		name, known := siteName(c.hello)
		if !known && c.timer == nil {
			c.timer = time.AfterFunc(namePatience, func() { c.start("") })
		}
		c.mu.Unlock()
		if known {
			c.start(name)
			<-c.ready
			if c.err != nil {
				return 0, c.err
			}
		}
		return len(p), nil
	}
	c.mu.Unlock()
	<-c.ready
	if c.err != nil {
		return 0, c.err
	}
	return c.conn.Write(p)
}

func (c *namedConn) Read(p []byte) (int, error) {
	select {
	case <-c.ready:
	case <-c.done:
		return 0, net.ErrClosed
	}
	if c.err != nil {
		return 0, c.err
	}
	return c.conn.Read(p)
}

func (c *namedConn) Close() error {
	c.once.Do(func() { close(c.done) })
	c.start("") // does nothing if it has started; else it ends at once, as done is closed
	<-c.ready
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

func (c *namedConn) CloseRead() error {
	select {
	case <-c.ready:
	default:
		return nil
	}
	if h, ok := c.conn.(interface{ CloseRead() error }); ok {
		return h.CloseRead()
	}
	return nil
}

func (c *namedConn) CloseWrite() error {
	c.start("")
	<-c.ready
	if h, ok := c.conn.(interface{ CloseWrite() error }); ok {
		return h.CloseWrite()
	}
	return nil
}

func (c *namedConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readTill = t
	select {
	case <-c.ready:
		if c.conn != nil {
			return c.conn.SetReadDeadline(t)
		}
	default:
	}
	return nil
}

func (c *namedConn) SetWriteDeadline(time.Time) error { return nil }
func (c *namedConn) SetDeadline(t time.Time) error    { return c.SetReadDeadline(t) }
func (c *namedConn) LocalAddr() net.Addr              { return &net.TCPAddr{IP: net.IPv4zero} }
func (c *namedConn) RemoteAddr() net.Addr             { return &net.TCPAddr{IP: net.ParseIP(c.host), Port: c.port} }

// Matches run over UDP, where nothing says that a network drops the packets. So a match starts the direct
// way, which is the fastest, and if no answer comes it is sent both ways: the first to answer keeps it.
const (
	udpPatience = 1500 * time.Millisecond
	udpMemory   = 10 * time.Minute // how long the next match skips the wait after the tunnel won
)

type matchPacket struct {
	data []byte
	from net.Addr
}

type matchConn struct {
	net.PacketConn // the direct way
	open           func() (net.PacketConn, error)
	won            func(tunnel bool)
	patience       time.Duration

	mu      sync.Mutex
	first   time.Time
	opening bool
	tunnel  net.PacketConn
	till    time.Time

	winner atomic.Int32 // 1 direct, 2 tunnel
	in     chan matchPacket
	once   sync.Once
	done   chan struct{}
}

func newMatchConn(direct net.PacketConn, patience time.Duration, open func() (net.PacketConn, error), won func(bool)) *matchConn {
	c := &matchConn{PacketConn: direct, open: open, won: won, patience: patience, in: make(chan matchPacket, 64), done: make(chan struct{})}
	go c.receive(direct, 1)
	return c
}

func (c *matchConn) receive(pc net.PacketConn, way int32) {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.EOF) {
				select {
				case <-c.done:
					return
				case <-time.After(50 * time.Millisecond): // Windows reports a refused packet as a read error
					continue
				}
			}
			return
		}
		if c.winner.CompareAndSwap(0, way) {
			c.won(way == 2)
		}
		if c.winner.Load() != way {
			return
		}
		select {
		case c.in <- matchPacket{append([]byte(nil), buf[:n]...), from}:
		case <-c.done:
			return
		}
	}
}

func (c *matchConn) WriteTo(p []byte, to net.Addr) (int, error) {
	switch c.winner.Load() {
	case 1:
		return c.PacketConn.WriteTo(p, to)
	case 2:
		return c.tunnel.WriteTo(p, to)
	}
	c.mu.Lock()
	if c.first.IsZero() {
		c.first = time.Now()
	}
	if !c.opening && time.Since(c.first) >= c.patience {
		c.opening = true
		go func() {
			pc, err := c.open()
			if err != nil {
				return
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			select {
			case <-c.done:
				pc.Close()
				return
			default:
			}
			c.tunnel = pc
			go c.receive(pc, 2)
		}()
	}
	tunnel := c.tunnel
	c.mu.Unlock()
	if tunnel != nil {
		tunnel.WriteTo(p, to)
	}
	c.PacketConn.WriteTo(p, to) // an error here only means that this way is closed
	return len(p), nil
}

func (c *matchConn) ReadFrom(p []byte) (int, net.Addr, error) {
	c.mu.Lock()
	till := c.till
	c.mu.Unlock()
	var late <-chan time.Time
	if !till.IsZero() {
		t := time.NewTimer(time.Until(till))
		defer t.Stop()
		late = t.C
	}
	select {
	case m := <-c.in:
		return copy(p, m.data), m.from, nil
	case <-late:
		return 0, nil, os.ErrDeadlineExceeded
	case <-c.done:
		return 0, nil, net.ErrClosed
	}
}

func (c *matchConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.till = t
	c.mu.Unlock()
	return nil
}
func (c *matchConn) SetDeadline(t time.Time) error { return c.SetReadDeadline(t) }

func (c *matchConn) Close() error {
	c.once.Do(func() { close(c.done) })
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tunnel != nil {
		c.tunnel.Close()
	}
	return c.PacketConn.Close()
}

// matchWays wraps the direct socket of a match, if there is a tunnel to fall back on.
func (b *Balancer) matchWays(direct net.PacketConn) net.PacketConn {
	t := b.GameTunnel()
	if t == nil || !b.gamesOn() {
		return direct
	}
	patience := udpPatience
	if time.Since(time.Unix(b.udpBlocked.Load(), 0)) < udpMemory {
		patience = 0
	}
	return newMatchConn(direct, patience, func() (net.PacketConn, error) {
		sl := b.S.AcquireNormal(Fam4, nil)
		if sl == nil {
			return nil, errors.New("no adapter for the tunnel")
		}
		defer b.S.ReleaseFor(sl, Fam4)
		ctx, cancel := context.WithTimeout(context.Background(), dialPatience)
		defer cancel()
		return t.ListenUDP(ctx, sl)
	}, func(tunnel bool) {
		if tunnel {
			t.Answered()
			b.udpBlocked.Store(time.Now().Unix())
		} else {
			b.udpBlocked.Store(0)
		}
	})
}
