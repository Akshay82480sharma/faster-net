package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"faster-net/internal/downloader"
	"faster-net/internal/logx"
	"faster-net/internal/nics"
	"faster-net/internal/platform"
	"faster-net/internal/state"
	"faster-net/internal/tray"
	"faster-net/internal/tun"
)

// hiddenLog is the flags that make a tray without a visible window keep a log. On Windows its console is
// only hidden, so the tray itself can't tell that nobody sees its messages. Elsewhere the macOS
// passwordless rule only matches a bare `tray`.
func hiddenLog(stateDir string) []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	return []string{"-stats", "0", "-log", filepath.Join(stateDir, "faster-net.log")}
}

func cmdTray(args []string) {
	fs := flag.NewFlagSet("tray", flag.ExitOnError)
	var c common
	c.register(fs)
	hidden := fs.Bool("hidden", true, "hide the console window of the elevated process")
	startOff := fs.Bool("off", false, "start with system-wide mode OFF (default: ON)")
	autoPause := fs.Bool("auto-pause", true, "pause by itself when fewer than two connections work, and resume when two do (pausing by hand always wins)")
	fs.Parse(args)

	if !platform.IsAdmin() {
		child := append([]string{"tray"}, args...)
		if c.stateDir != state.DefaultDir() { // the macOS passwordless rule only matches a bare `tray`
			child = append(child, "-state-dir", c.stateDir)
		}
		if *hidden && c.logFile == "" {
			child = append(child, hiddenLog(c.stateDir)...)
		}
		if err := platform.RelaunchTray(child, *hidden); err != nil {
			die(err)
		}
		fmt.Println("Approve the admin prompt. Look for the faster-net icon in the system tray (^ overflow arrow) or menu bar.")
		return
	}
	unseen = c.logFile != "" // only a tray without a visible window is given one
	if !platform.SingleInstance() {
		fmt.Println("faster-net is already running.")
		return
	}
	if c.logFile == "" {
		c.stats = 0 // nobody is watching a hidden console
		if !platform.HasConsole() {
			c.logFile = filepath.Join(c.stateDir, "faster-net.log") // windowless build: keep a log for diagnosis
		}
	}
	if err := c.setup(); err != nil {
		die(err)
	}
	if err := platform.CheckDriver(); err != nil {
		die(err)
	}
	defer nics.RestoreTethers()

	t := tun.New(nil)
	t.MTU = c.mtu
	mode := func() string {
		if t.IsOn() {
			return "system-wide (tray)"
		}
		return ""
	}
	sched, bal, err := c.boot(mode)
	if err != nil {
		die(err)
	}
	t.B = bal

	dlMgr := downloader.NewManager("", func() []nics.Nic {
		ns, _ := c.nics()
		return ns
	})
	dlServer, _ := startDashboard(dashboardAddr, dlMgr)
	if dlServer != nil {
		defer dlServer.Close()
		rememberDownloads(dlMgr)
		dlServer.SetStatusProvider(func() map[string]interface{} {
			vpnActive := false
			vpnSummary, vpnState := "", ""
			if bal.VPN != nil {
				vpnState = bal.VPN.State()
				vpnActive = bal.VPN.IsActive()
				vpnSummary = bal.VPN.StatusSummary()
			}
			return map[string]interface{}{
				"engine_active": t.IsOn(),
				"vpn_active":    vpnActive,
				"vpn_summary":   vpnSummary,
				"vpn_state":     vpnState,
			}
		})
		dlServer.SetTogglers(
			func(enable bool) error {
				if enable {
					return t.On()
				}
				t.Close()
				return nil
			},
			func(enable bool) error {
				if bal.VPN == nil {
					return errors.New("no proxy is set up")
				}
				bal.VPN.SetActive(enable)
				return nil
			},
		)
	}

	// Started at sign-in this process can beat the desktop shell by a fraction of a second. With no
	// taskbar the tray library fails to create the icon and never becomes ready, so wait for it.
	if !platform.WaitForTray(3 * time.Minute) {
		logx.Printf("warning: taskbar not found after 3 minutes, trying anyway\n")
	}
	ready := make(chan struct{})
	go func() { // safety net: if the icon still can't be created, exit so autostart can retry
		select {
		case <-ready:
		case <-time.After(30 * time.Second):
			logx.Printf("error: tray icon did not initialise within 30s; exiting so autostart can restart it\n")
			os.Exit(4)
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { // logout, `launchctl bootout`, kill: turn off cleanly instead of leaving routes behind
		<-sig
		t.Close()
		state.Clear(c.stateDir)
		nics.RestoreTethers()
		os.Exit(0)
	}()
	tray.Run(t, sched, bal, c.stateDir, version, !*startOff, *autoPause, ready)
	nics.RestoreTethers()
}
