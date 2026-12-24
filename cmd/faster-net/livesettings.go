package main

import (
	"os"
	"time"

	"faster-net/internal/engine"
	"faster-net/internal/logx"
	"faster-net/internal/state"
)

// liveSettings applies the saved priorities, overflow, mode and bypass rules, at start and again
// whenever the file changes, so `faster-net priority ...` and the dashboard work without a restart.
type liveSettings struct {
	dir       string
	sched     *engine.Scheduler
	bal       *engine.Balancer
	fixedMode bool // -mode was given and wins over the saved one

	modTime time.Time
	size    int64
}

func (l *liveSettings) apply() {
	fi, err := os.Stat(state.SpeedifyConfigPath(l.dir))
	if err != nil || (fi.ModTime().Equal(l.modTime) && fi.Size() == l.size) {
		return
	}
	l.modTime, l.size = fi.ModTime(), fi.Size()
	cfg, err := state.LoadSpeedifyConfig(l.dir)
	if err != nil {
		logx.Printf("warning: %v (settings kept as they were)\n", err)
		return
	}
	l.sched.SetPriorities(cfg.Priorities)
	l.sched.SetOverflow(cfg.OverflowMbps)
	if m, ok := engine.ParseMode(cfg.Mode); ok && !l.fixedMode {
		l.sched.SetMode(m)
	}
	if l.bal.Bypass != nil {
		l.bal.Bypass.Replace(cfg.BypassDomains, cfg.BypassIPs, cfg.BypassPorts)
	}
}
