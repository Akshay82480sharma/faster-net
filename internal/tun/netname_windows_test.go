package tun

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
	wun "golang.zx2c4.com/wireguard/tun"
)

// An adapter Windows doesn't know: every real connection is looked at, and none is renamed.
func TestRenameNetworkLeavesOthersAlone(t *testing.T) {
	old, err := renameNetwork(windows.GUID{Data1: 0xfa57e4}, "must not appear")
	if err != nil || old != "" {
		t.Fatalf("got %q, %v", old, err)
	}
}

// Renames the network of a running FasterNet: FASTERNET_LIVE_NAME=1 go test -run NameNetworkLive ./internal/tun
func TestNameNetworkLive(t *testing.T) {
	if os.Getenv("FASTERNET_LIVE_NAME") == "" {
		t.Skip("changes this computer's network name")
	}
	old, err := renameNetwork(*wun.WintunStaticRequestedGUID, networkName)
	t.Logf("was %q", old)
	if err != nil || old == "" {
		t.Fatalf("not renamed: %v", err)
	}
	if now, err := renameNetwork(*wun.WintunStaticRequestedGUID, networkName); err != nil || now != networkName {
		t.Fatalf("now %q, %v", now, err)
	}
}
