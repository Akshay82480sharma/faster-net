package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"faster-net/internal/engine"
	"faster-net/internal/nics"
	"faster-net/internal/state"
)

func TestGameTunnelSwitch(t *testing.T) {
	dir := t.TempDir()
	if setGameTunnel(dir, "on") == nil {
		t.Fatal("switched on without a file")
	}
	file := filepath.Join(t.TempDir(), "x.conf")
	os.WriteFile(file, []byte("[Interface]\nPrivateKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nAddress = 10.9.0.2/32\n[Peer]\nPublicKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nEndpoint = 192.0.2.1:2408\n"), 0o600)
	sched := engine.NewScheduler([]nics.Nic{{Name: "Wi-Fi", IP: net.ParseIP("10.0.0.1"), Weight: 1}})
	l := &liveSettings{dir: dir, sched: sched, bal: engine.NewBalancer(sched)}
	for _, step := range []struct {
		what string
		on   bool
	}{{file, true}, {"off", false}, {"on", true}} {
		if err := setGameTunnel(dir, step.what); err != nil {
			t.Fatal(err)
		}
		l.modTime = l.modTime.Add(-1) // two changes within the file system's clock tick
		l.apply()
		if got := l.bal.GameTunnel() != nil; got != step.on {
			t.Fatalf("after %q: tunnel in place: %v", step.what, got)
		}
	}
	if err := setGameTunnel(dir, os.DevNull); err == nil {
		t.Error("an empty file was accepted")
	}
	if b, _ := os.ReadFile(state.GameTunnelPath(dir)); len(b) == 0 {
		t.Error("a bad file replaced the good one")
	}
}
