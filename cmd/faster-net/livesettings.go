package main

import (
	"fmt"
	"os"
	"time"

	"faster-net/internal/engine"
	"faster-net/internal/gametunnel"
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

	tunnel     string // which game tunnel is in place, "" for none
	wantTunnel bool
}

// applyTunnel installs the tunnel for blocked games when it is switched on or its file changes.
func (l *liveSettings) applyTunnel() {
	want := ""
	path := state.GameTunnelPath(l.dir)
	if l.wantTunnel {
		if fi, err := os.Stat(path); err == nil {
			want = fmt.Sprint(fi.ModTime().UnixNano(), fi.Size())
		}
	}
	if want == l.tunnel {
		return
	}
	l.tunnel = want
	if want == "" {
		l.bal.SetGameTunnel(nil)
		return
	}
	t, err := gametunnel.Load(path)
	if err != nil {
		logx.Printf("warning: the game tunnel's file can't be used: %v\n", err)
		l.bal.SetGameTunnel(nil)
		return
	}
	l.bal.SetGameTunnel(t)
}

func (l *liveSettings) apply() {
	defer l.applyTunnel()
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
	l.wantTunnel = cfg.GameTunnel
	if m, ok := engine.ParseMode(cfg.Mode); ok && !l.fixedMode {
		l.sched.SetMode(m)
	}
	if l.bal.Bypass != nil {
		l.bal.Bypass.Replace(cfg.BypassDomains, cfg.BypassIPs, cfg.BypassPorts)
	}
}
