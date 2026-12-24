package vpn

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"

	"faster-net/internal/engine"
)

// socksServer accepts every CONNECT until it is closed.
func socksServer(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 256)
				if _, err := c.Read(buf); err != nil {
					return
				}
				c.Write([]byte{5, 0})
				if _, err := c.Read(buf); err != nil {
					return
				}
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 80})
				io.Copy(io.Discard, c)
			}()
		}
	}()
	return ln
}

// The state shown to the user must come from real connections, never from the switch alone.
func TestStateIsReal(t *testing.T) {
	ln := socksServer(t)
	m := NewManager(&Config{Type: TypeSocks5, Server: ln.Addr().String(), Killswitch: true})
	dial := func() error {
		c, err := m.DialTCP(context.Background(), &engine.Slot{}, engine.Fam4, "example.com", 80)
		if err == nil {
			c.Close()
		}
		return err
	}
	want := func(when, state, words string) {
		t.Helper()
		if got := m.State(); got != state {
			t.Errorf("%s: state %q, want %q", when, got, state)
		}
		if got := m.StatusSummary(); !strings.HasPrefix(got, words) {
			t.Errorf("%s: summary %q, want %q...", when, got, words)
		}
	}
	want("at first", StateOff, "Off")
	m.SetActive(true)
	want("switched on", StateWaiting, "On, not used yet")
	if err := dial(); err != nil {
		t.Fatal(err)
	}
	want("after a connection", StateWorking, "Working")
	ln.Close()
	dial()
	want("after one failure", StateWorking, "Working")
	dial()
	dial()
	want("after three failures", StateFailing, "Not connecting")
	m.SetActive(false)
	m.SetActive(true)
	want("switched on again", StateWaiting, "On, not used yet")
	if dial() == nil {
		t.Fatal("the proxy is gone but dialing worked")
	}
	want("never worked", StateFailing, "Not connecting")
}

func TestUnsupportedTypes(t *testing.T) {
	for raw, ok := range map[string]bool{
		"socks5://h:1080": true, "socks5s://h:1080": true, "https://h:443": true, "http://h:8080": true,
		"wg://h:51820": false, "ss://h:8388": false,
	} {
		cfg, err := ParseURL(raw)
		if err != nil {
			t.Fatal(raw, err)
		}
		if err := cfg.Unsupported(); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
}
