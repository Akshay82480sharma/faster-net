package engine

import (
	"context"
	"io"
	"net"
	"testing"

	"faster-net/internal/nics"
)

func echoServer(t *testing.T) int {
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
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// While merging, a connection to an address that goes around FasterNet (every private network is one)
// used to crash the program: it had no adapter, and the tunnel counted it on one.
func TestBypassedConnectionWhileMerging(t *testing.T) {
	port := echoServer(t)
	phone := nic("Ethernet 3", "127.0.0.1", 1)
	phone.Desc = "SAMSUNG Mobile USB Remote NDIS Network Device"
	b := NewBalancer(NewScheduler([]nics.Nic{phone, nic("Wi-Fi", "127.0.0.1", 1)}))
	b.Bypass.AddPort(port)
	for range 6 { // always the same, normal connection: not shared out, and not the phone
		c, err := b.DialPinned(context.Background(), "127.0.0.1", port)
		if err != nil {
			t.Fatal(err)
		}
		if name := c.(*slotConn).sl.Name; name != "Wi-Fi" {
			t.Fatalf("went over %s, want Wi-Fi", name)
		}
		c.Write([]byte("hello"))
		buf := make([]byte, 5)
		if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hello" {
			t.Fatalf("got %q, %v", buf, err)
		}
		c.Close()
	}
	for _, s := range b.S.Snapshot() {
		if s.Active != 0 {
			t.Errorf("%s still counts %d connections", s.Name, s.Active)
		}
	}
}
