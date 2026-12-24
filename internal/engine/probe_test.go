package engine

import (
	"testing"
	"time"

	"faster-net/internal/nics"
)

// One failed probe on a quiet link takes it out of use, and one good probe brings it back at once.
func TestProbeResultsTakeEffectAtOnce(t *testing.T) {
	s := NewScheduler([]nics.Nic{nic("Phone1", "192.168.42.129", 1)})
	sl := s.slots[0]
	for i, up := range []bool{true, false, true} {
		s.SetState(sl, Fam4, up)
		if got := sl.state[Fam4] == stateUp; got != up {
			t.Fatalf("probe %d: up = %v, want %v", i, got, up)
		}
	}
}

// "Never" has to hold when the other adapters are down too: it is what keeps a metered phone unused.
func TestNeverIsNotAFallback(t *testing.T) {
	s := NewScheduler([]nics.Nic{nic("Wi-Fi", "10.0.0.1", 1), nic("Phone", "10.0.0.2", 1)})
	s.SetPriority("Phone", PriorityNever)
	s.SetState(s.slots[0], Fam4, false)
	if got := s.Acquire(nil); got == nil || got.Name != "Wi-Fi" {
		t.Fatalf("got %v, want Wi-Fi", got)
	}
	s.SetPriority("Wi-Fi", PriorityNever) // now every adapter is "never": better any link than none
	if s.Acquire(nil) == nil {
		t.Fatal("no adapter at all")
	}
}

// The adapter chosen for games wins over a USB phone listed before it.
func TestChosenGameAdapterWins(t *testing.T) {
	phone := nic("Ethernet 3", "10.0.0.2", 1)
	phone.Desc = "SAMSUNG Mobile USB Remote NDIS Network Device"
	s := NewScheduler([]nics.Nic{phone, nic("Ethernet", "10.0.0.1", 1)})
	s.SetGameNic("ethernet")
	for range 4 {
		if got := s.AcquireGame(Fam4, nil); got == nil || got.Name != "Ethernet" {
			t.Fatalf("got %v, want the chosen adapter", got)
		}
	}
}

// An adapter without internet carries nothing, so it can never be measured. It must not hold up the
// weights of the ones that work.
func TestDeadAdapterDoesNotFreezeTheWeights(t *testing.T) {
	s := NewScheduler([]nics.Nic{nic("fast", "10.0.0.1", 1), nic("slow", "10.0.0.2", 1), nic("dead", "10.0.0.3", 1)})
	s.SetAuto(true)
	for i, sl := range s.slots {
		s.SetState(sl, Fam4, i < 2)
	}
	s.slots[0].peak[Fam4], s.slots[1].peak[Fam4] = 10e6, 6e6
	s.Tick(time.Second)
	if fast, slow := s.slots[0].weight[Fam4], s.slots[1].weight[Fam4]; fast <= slow {
		t.Fatalf("weights %.2f and %.2f do not follow the speeds", fast, slow)
	}
}
