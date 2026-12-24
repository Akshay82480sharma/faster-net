package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"faster-net/internal/nics"
)

// blockingNet is a network that cuts every secure connection that names a game's site.
func blockingNet(t *testing.T, server string) (port int) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 32<<10)
				n, _ := c.Read(buf)
				if strings.Contains(string(buf[:n]), "riotgames") {
					c.(*net.TCPConn).SetLinger(0)
					return
				}
				up, err := net.Dial("tcp4", server)
				if err != nil {
					return
				}
				defer up.Close()
				up.Write(buf[:n])
				go io.Copy(up, c)
				io.Copy(c, up)
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

type fakeTunnel struct {
	server  string // where every TCP connection goes
	udp     string
	dials   atomic.Int32
	answers atomic.Int32
	broken  bool
}

func (f *fakeTunnel) DialTCP(ctx context.Context, sl *Slot, host string, port int) (net.Conn, error) {
	f.dials.Add(1)
	if f.broken {
		return nil, errors.New("no way through")
	}
	return net.Dial("tcp4", f.server)
}
func (f *fakeTunnel) ListenUDP(context.Context, *Slot) (net.PacketConn, error) {
	f.dials.Add(1)
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	return redirect{pc, f.udp}, err
}
func (f *fakeTunnel) Answered()     { f.answers.Add(1) }
func (f *fakeTunnel) State() string { return "working" }
func (f *fakeTunnel) Close()        {}

type redirect struct {
	net.PacketConn
	to string
}

func (r redirect) WriteTo(p []byte, _ net.Addr) (int, error) {
	a, _ := net.ResolveUDPAddr("udp4", r.to)
	return r.PacketConn.WriteTo(p, a)
}

// get makes a real secure request through a connection that came out of the tunnel adapter.
func get(b *Balancer, port int, site string) error {
	raw := &namedConn{b: b, host: "127.0.0.1", port: port, ready: make(chan struct{}), done: make(chan struct{})}
	defer raw.Close()
	c := tls.Client(raw, &tls.Config{ServerName: site, InsecureSkipVerify: true})
	if err := c.Handshake(); err != nil {
		return err
	}
	io.WriteString(c, "GET / HTTP/1.0\r\n\r\n")
	b2, err := io.ReadAll(c)
	if err == nil && !strings.HasPrefix(string(b2), "HTTP/1.") {
		err = errors.New("no answer")
	}
	return err
}

func TestBlockedGameSiteGoesThroughTheTunnel(t *testing.T) {
	site := httptest.NewTLSServer(nil)
	defer site.Close()
	server := site.Listener.Addr().String()
	port := blockingNet(t, server)
	b := NewBalancer(NewScheduler([]nics.Nic{nic("Wi-Fi", "127.0.0.1", 1)}))
	if get(b, port, "auth.riotgames.com") == nil {
		t.Fatal("the test's network blocks nothing")
	}
	tun := &fakeTunnel{server: server}
	b.SetGameTunnel(tun)
	if err := get(b, port, "auth.riotgames.com"); err != nil {
		t.Fatal("a game's site is still blocked:", err)
	}
	if err := get(b, port, "www.example.com"); err != nil {
		t.Fatal("another site:", err)
	}
	if n := tun.dials.Load(); n != 1 {
		t.Fatalf("%d connections used the tunnel, want only the game's", n)
	}
	for _, s := range b.S.Snapshot() {
		if s.Active != 0 {
			t.Errorf("%s still counts %d connections", s.Name, s.Active)
		}
	}
}

func TestGameSiteUsesAUSBPhoneFirst(t *testing.T) {
	site := httptest.NewTLSServer(nil)
	defer site.Close()
	phone := nic("Ethernet 3", "127.0.0.1", 1)
	phone.Desc = "SAMSUNG Mobile USB Remote NDIS Network Device"
	b := NewBalancer(NewScheduler([]nics.Nic{nic("Wi-Fi", "127.0.0.1", 1), phone}))
	tun := &fakeTunnel{broken: true}
	b.SetGameTunnel(tun)
	if err := get(b, site.Listener.Addr().(*net.TCPAddr).Port, "auth.riotgames.com"); err != nil {
		t.Fatal(err)
	}
	if tun.dials.Load() != 0 {
		t.Error("the tunnel was used although a phone is there")
	}
	for _, s := range b.S.Snapshot() {
		if (s.Name == "Ethernet 3") != (s.Total == 1) {
			t.Errorf("%s carried %d connections", s.Name, s.Total)
		}
	}
}

func TestSiteName(t *testing.T) {
	var hello []byte
	c, s := net.Pipe()
	go tls.Client(c, &tls.Config{ServerName: "Auth.RiotGames.com"}).Handshake()
	buf := make([]byte, 32<<10)
	n, _ := s.Read(buf)
	hello = buf[:n]
	c.Close()
	if name, known := siteName(hello); !known || !isGameSite(name) {
		t.Fatalf("got %q, %v", name, known)
	}
	if _, known := siteName(hello[:n/2]); known {
		t.Error("half a message was enough")
	}
	if name, known := siteName([]byte("GET / HTTP/1.1\r\n")); name != "" || !known {
		t.Error("a plain request has no name to wait for")
	}
	for s, want := range map[string]bool{"pd.ap.a.pvp.net": true, "riotgames.com.": true, "notpvp.net": false, "riotgames.com.evil.example": false, "": false} {
		if isGameSite(s) != want {
			t.Errorf("isGameSite(%q) = %v", s, !want)
		}
	}
}

func udpEcho(t *testing.T, silent bool) string {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 2000)
		for {
			n, a, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if !silent {
				pc.WriteTo(buf[:n], a)
			}
		}
	}()
	return pc.LocalAddr().String()
}

func TestMatchFallsBackToTheTunnel(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		server, _ := net.ResolveUDPAddr("udp4", udpEcho(t, blocked))
		direct, _ := net.ListenPacket("udp4", "127.0.0.1:0")
		tun := &fakeTunnel{udp: udpEcho(t, false)}
		won := make(chan bool, 1)
		c := newMatchConn(direct, 300*time.Millisecond, func() (net.PacketConn, error) { return tun.ListenUDP(nil, nil) }, func(b bool) { won <- b })
		stop := time.After(5 * time.Second)
		got := make(chan struct{})
		go func() {
			buf := make([]byte, 100)
			c.SetReadDeadline(time.Now().Add(5 * time.Second))
			if n, _, err := c.ReadFrom(buf); err == nil && string(buf[:n]) == "ping" {
				close(got)
			}
		}()
	send:
		for {
			c.WriteTo([]byte("ping"), server)
			select {
			case <-got:
				break send
			case <-stop:
				t.Fatalf("blocked=%v: no answer", blocked)
			case <-time.After(20 * time.Millisecond):
			}
		}
		if w := <-won; w != blocked || (tun.dials.Load() > 0) != blocked {
			t.Errorf("blocked=%v: went through the tunnel: %v, opened %d times", blocked, w, tun.dials.Load())
		}
		c.SetReadDeadline(time.Now().Add(-time.Second))
		c.Close()
		if _, _, err := c.ReadFrom(make([]byte, 9)); err == nil && blocked {
			t.Log("a late packet was still waiting") // allowed
		}
	}
}

// A phone on the same Wi-Fi passes the block on.
func TestBlockedPhoneIsLeftOut(t *testing.T) {
	site := httptest.NewTLSServer(nil)
	defer site.Close()
	server := site.Listener.Addr().String()
	port := blockingNet(t, server)
	phone := nic("Ethernet 3", "127.0.0.1", 1)
	phone.Desc = "SAMSUNG Mobile USB Remote NDIS Network Device"
	b := NewBalancer(NewScheduler([]nics.Nic{nic("Wi-Fi", "127.0.0.1", 1), phone}))
	tun := &fakeTunnel{server: server}
	b.SetGameTunnel(tun)
	for range 3 {
		if err := get(b, port, "auth.riotgames.com"); err != nil {
			t.Fatal(err)
		}
	}
	if n := tun.dials.Load(); n != 3 {
		t.Errorf("%d of 3 connections used the tunnel", n)
	}
	for _, s := range b.S.Snapshot() {
		if s.Active != 0 {
			t.Errorf("%s still counts %d connections", s.Name, s.Active)
		}
		if s.Name == "Ethernet 3" && s.Total != 1 {
			t.Errorf("the blocked phone was tried %d times, want once", s.Total)
		}
	}
}
