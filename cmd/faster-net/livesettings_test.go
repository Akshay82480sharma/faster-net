package main

import (
	"net"
	"testing"

	"faster-net/internal/engine"
	"faster-net/internal/nics"
	"faster-net/internal/state"
)

func TestSettingsApplyWhileRunning(t *testing.T) {
	dir := t.TempDir()
	sched := engine.NewScheduler([]nics.Nic{{Name: "Wi-Fi", IP: net.ParseIP("10.0.0.1"), Weight: 1}, {Name: "Phone", IP: net.ParseIP("10.0.0.2"), Weight: 1}})
	bal := engine.NewBalancer(sched)
	l := &liveSettings{dir: dir, sched: sched, bal: bal}
	l.apply() // no file yet: nothing changes
	save := func(c state.SpeedifyConfig) {
		t.Helper()
		if err := state.SaveSpeedifyConfig(dir, &c); err != nil {
			t.Fatal(err)
		}
		l.apply()
	}
	save(state.SpeedifyConfig{Mode: "speed", OverflowMbps: 30, Priorities: map[string]string{"Phone": "never"}, BypassPorts: []int{8443}})
	if sched.Mode() != engine.ModeSpeed || sched.Overflow() != 30 || sched.GetPriority("Phone") != engine.PriorityNever || !bal.Bypass.Matches("203.0.113.1", 8443) {
		t.Fatal("the saved settings were not applied")
	}
	save(state.SpeedifyConfig{Mode: "aggregate", Priorities: map[string]string{"Phone": "always"}})
	if sched.Mode() != engine.ModeAggregate || sched.Overflow() != 0 || sched.GetPriority("Phone") != engine.PriorityAlways || bal.Bypass.Matches("203.0.113.1", 8443) {
		t.Fatal("the change was not applied")
	}
	l.fixedMode = true
	save(state.SpeedifyConfig{Mode: "streaming"})
	if sched.Mode() != engine.ModeAggregate {
		t.Fatal("-mode must win over the saved mode")
	}
}
