package main

import (
	"errors"
	"flag"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"faster-net/internal/downloader"
	"faster-net/internal/logx"
	"faster-net/internal/nics"
	"faster-net/internal/platform"
	"faster-net/internal/state"
)

const (
	dashboardAddr = "127.0.0.1:42424"
	// takeOver is how long the copy with administrator rights gets to start. With phones connected it
	// checks their addresses first, which takes a few seconds.
	takeOver = 30 * time.Second
	// appIdle is how long the app stays once its window is closed. A hidden window still asks for news
	// about once a minute.
	appIdle = 3 * time.Minute
)

// cmdApp opens the dashboard at once, without administrator rights. Merging needs them, so its button
// there asks: a prompt before any window is easy to miss, and then nothing seems to happen.
func cmdApp(args []string) {
	fs := flag.NewFlagSet("app", flag.ExitOnError)
	var c common
	c.register(fs)
	fs.Parse(args)
	if c.logFile == "" && !platform.HasConsole() {
		c.logFile = filepath.Join(c.stateDir, "faster-net-app.log")
	}
	if err := c.setup(); err != nil {
		die(err)
	}
	if answers(dashboardAddr) {
		platform.OpenDesktopApp()
		return
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	host := &appHost{
		addr: dashboardAddr, saved: filepath.Join(state.DefaultDir(), "downloads"), stop: sig, takeOver: takeOver, idle: appIdle,
		opened: platform.OpenDesktopApp,
		elevate: func() error {
			return platform.RelaunchTray(append([]string{"tray"}, hiddenLog(state.DefaultDir())...), true)
		},
		nics: func() []nics.Nic { ns, _ := c.nics(); return ns },
	}
	if err := host.run(); err != nil {
		die(err)
	}
}

func answers(addr string) bool {
	conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// appHost serves the dashboard until a copy with administrator rights takes over.
type appHost struct {
	addr, saved    string
	stop           chan os.Signal
	takeOver, idle time.Duration
	opened         func()
	elevate        func() error
	nics           func() []nics.Nic
}

func (h *appHost) run() error {
	first := true
	for {
		m := downloader.NewManager("", h.nics)
		srv, err := startDashboard(h.addr, m)
		if err != nil {
			return err
		}
		m.KeepIn(h.saved, downloader.SaveDirs()...)
		granted := make(chan struct{}, 1)
		srv.SetElevator(func() error {
			if err := h.elevate(); err != nil {
				logx.Printf("no administrator rights: %v\n", err)
				return errors.New("Windows didn't give FasterNet permission. Press Start merging to try again")
			}
			select {
			case granted <- struct{}{}:
			default:
			}
			return nil
		})
		if first {
			h.opened()
			first = false
		}
		tick := time.NewTicker(h.idle / 180)
		quiet, seen := 0, int64(0) // counted in ticks, so that time asleep is not taken for a closed window
	wait:
		for {
			select {
			case <-h.stop:
				tick.Stop()
				m.PauseAll()
				return srv.Close()
			case <-tick.C:
				if n := srv.Requests(); n != seen || m.Busy() {
					quiet, seen = 0, n
					continue
				}
				if quiet++; quiet > 180 {
					logx.Printf("the window was closed\n")
					tick.Stop()
					return srv.Close()
				}
			case <-granted:
				break wait
			}
		}
		tick.Stop()
		time.Sleep(300 * time.Millisecond) // let the answer to the button reach the window
		m.PauseAll()                       // the other copy lists them, to be resumed there
		srv.Close()
		for end := time.Now().Add(h.takeOver); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if answers(h.addr) {
				return nil
			}
		}
		logx.Printf("the copy with administrator rights didn't answer, see faster-net.log; showing the window from here again\n")
	}
}

// startDashboard waits a moment for the port: the app without administrator rights may be about to
// give it up.
func startDashboard(addr string, m *downloader.Manager) (*downloader.Server, error) {
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		srv, err := downloader.StartServer(addr, m)
		if err == nil || time.Now().After(end) {
			return srv, err
		}
	}
}
