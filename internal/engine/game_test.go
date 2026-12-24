package engine

import (
	"context"
	"net"
	"testing"

	"faster-net/internal/nics"
)

// Matches themselves run over UDP, so UDP flows must follow the phone too, not only TCP.
func TestGameUDPUsesThePhone(t *testing.T) {
	phone := nic("Ethernet 3", "127.0.0.2", 1)
	phone.Desc = "SAMSUNG Mobile USB Remote NDIS Network Device"
	b := NewBalancer(NewScheduler([]nics.Nic{nic("Wi-Fi", "127.0.0.1", 1), phone}))
	used := func(port int) map[string]int {
		seen := map[string]int{}
		for i := 0; i < 40; i++ { // each is a random pick, so few of them could all land on one link
			pc, err := b.ListenUDPTarget(context.Background(), Fam4, &net.UDPAddr{IP: net.ParseIP("203.0.113.1"), Port: port}, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer pc.Close()
			seen[pc.LocalAddr().(*net.UDPAddr).IP.String()]++
		}
		return seen
	}
	if got := used(7500); got["127.0.0.2"] != 40 {
		t.Errorf("game flows used %v, want only the phone", got)
	}
	if got := used(443); got["127.0.0.1"] == 0 || got["127.0.0.2"] == 0 {
		t.Errorf("other flows used %v, want both links", got)
	}
}

func TestGameUDPWithoutPhone(t *testing.T) {
	b := NewBalancer(NewScheduler([]nics.Nic{nic("Wi-Fi", "127.0.0.1", 1)}))
	pc, err := b.ListenUDPTarget(context.Background(), Fam4, &net.UDPAddr{IP: net.ParseIP("203.0.113.1"), Port: 7500}, 0)
	if err != nil {
		t.Fatal("a game must still work without a phone:", err)
	}
	pc.Close()
}
