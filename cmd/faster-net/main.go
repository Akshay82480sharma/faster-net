package main

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"net"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"faster-net/internal/downloader"
	"faster-net/internal/engine"
	"faster-net/internal/icon"
	"faster-net/internal/logx"
	"faster-net/internal/nics"
	"faster-net/internal/platform"
	"faster-net/internal/state"
	"faster-net/internal/tun"
	"faster-net/internal/vpn"
	"os/exec"
	"path/filepath"
)

const usage = `FasterNet v3.0: use Wi-Fi, Ethernet and phone internet at the same time.

  faster-net tray       tray icon: its menu turns system-wide ON/OFF and shows speeds
  faster-net run        system-wide ON in a console window (asks for admin/root); Ctrl+C or "off" turns it OFF
  faster-net on|off     turn system-wide mode on/off in a running tray (off also works for run)
  faster-net quit       turn it off and exit the tray
  faster-net status     show whether it is on, and per-adapter load (-waybar: for a waybar module)
  faster-net limit <adapter> <Mbit/s>   cap an adapter (0 or unlimited removes the cap)
  faster-net limit      list the saved speed limits
  faster-net alias <adapter> [name]   set a display name (omit name to remove it)
  faster-net update-check on|off   the tray asks GitHub for a newer version (on by default)
  faster-net internet-check <check|DNS servers>   how a connection is tested for internet, for networks
                       that block 1.1.1.1 and 8.8.8.8 (run it alone for the choices)
  faster-net socks      plain SOCKS5 proxy on 127.0.0.1:1080 (no admin, per-app)
  faster-net vpn on [proxy]|off|status  send traffic through a SOCKS5 or HTTPS proxy
  faster-net hotspot [bond|status|on|off]  share merged combined speed to phones/tablets via Mobile Hotspot
  faster-net tethers    show all connected phone USB tethers and conflict status
  faster-net fix-tethers automatically resolve IP collisions among multiple phones
  faster-net list       show detected adapters
  faster-net download <url> [dir]  dynamic multi-WAN parallel download for any file
  faster-net priority <adapter> [always|secondary|backup|never]  when a connection is used
  faster-net overflow [mbps]       engage secondary/cellular adapters only above this speed
  faster-net mode [speed|aggregate|streaming|redundant]  how new connections are shared out
  faster-net bypass [add|rem|list] [domain|ip|port]  sites, addresses or ports to leave alone
  faster-net autostart on|off|status   start the tray at sign-in (Windows: no UAC prompt)
  faster-net cleanup    remove leftover routes after a crash (admin/root)
  faster-net install    macOS: sudo faster-net install lets the tray start without a password
  faster-net version

Flags for run/socks/tray:
  -include "WiFi,Ethernet 3"  -weight "Name=3"  -auto-weight=false  -stats 5s
  -vpn "socks5://user:pass@host:1080"  -vpn-killswitch=true  -warp
Phone hotspots: -phone-cooling (slow a phone down after long heavy use)  -phone-cool 20  -phone "Name"
`

type weightFlags map[string]float64

func (w weightFlags) String() string { return "" }
func (w weightFlags) Set(v string) error {
	i := strings.LastIndex(v, "=")
	if i < 1 {
		return fmt.Errorf(`want "Name=3", got %q`, v)
	}
	n, err := strconv.ParseFloat(v[i+1:], 64)
	if err != nil || !(n > 0) || math.IsInf(n, 0) { // NaN is not > 0 either
		return fmt.Errorf("weight must be > 0 in %q", v)
	}
	w[v[:i]] = n
	return nil
}

type common struct {
	include       string
	weights       weightFlags
	rescan        time.Duration
	stats         time.Duration
	auto          bool
	logFile       string
	stateDir      string
	ipv6          string
	mtu           int
	pprof         string
	vpnURL        string
	vpnConf       string
	vpnKillswitch bool
	vpnDNS        string
	mode          string
	minWeight     float64
	fixTethers    bool
	cloudflare    bool
	warp          bool
	gameNic       string
	phones        string
	cooling       optBool
	cool          float64
}

// optBool is a bool flag that remembers whether it was given, so a saved choice applies unless
// the command line says otherwise.
type optBool struct{ set, val bool }

func (b *optBool) String() string   { return strconv.FormatBool(b.val) }
func (b *optBool) IsBoolFlag() bool { return true }
func (b *optBool) Set(v string) error {
	val, err := strconv.ParseBool(v)
	if err != nil {
		return err
	}
	b.set, b.val = true, val
	return nil
}

// or is the flag's value if it was given, else def.
func (b *optBool) or(def bool) bool {
	if b.set {
		return b.val
	}
	return def
}

func (c *common) register(fs *flag.FlagSet) {
	c.weights = weightFlags{}
	fs.StringVar(&c.include, "include", "", "comma-separated adapter names to use (default: all non-virtual)")
	fs.Var(c.weights, "weight", `fixed adapter weight, repeatable: -weight "Wi-Fi=3"`)
	fs.DurationVar(&c.rescan, "rescan", 3*time.Second, "adapter re-scan interval")
	fs.DurationVar(&c.stats, "stats", 5*time.Second, "stats print interval (0 = off)")
	fs.BoolVar(&c.auto, "auto-weight", true, "weight adapters by measured throughput (off when -weight is given)")
	fs.StringVar(&c.ipv6, "ipv6", "auto", "auto: IPv6 only if every adapter has it (else apps use IPv4 on all adapters); on: always; off: never")
	fs.IntVar(&c.mtu, "mtu", tun.DefaultMTU, "MTU of the virtual adapter (1280-65535); larger means fewer packets and less CPU")
	fs.Var(&c.cooling, "phone-cooling", "hold a phone hotspot to -phone-cool after 3 minutes of heavy use, until it has had a rest (default: the tray's saved choice, off unless ticked)")
	fs.Float64Var(&c.cool, "phone-cool", engine.DefaultCoolMbps, "Mbit/s a phone hotspot is held to by -phone-cooling (0 = never held back)")
	fs.StringVar(&c.phones, "phone", "", "comma-separated adapters to treat as phone hotspots, besides the iPhones faster-net recognises by itself")
	fs.StringVar(&c.pprof, "pprof", "", "serve Go's profiler on this loopback address, e.g. 127.0.0.1:6060")
	fs.StringVar(&c.logFile, "log", "", "write output to this file instead of the console")
	fs.StringVar(&c.stateDir, "state-dir", state.DefaultDir(), "where status/off marker files live")
	fs.StringVar(&c.vpnURL, "vpn", "", "VPN URL e.g. socks5://user:pass@host:1080, socks5s://..., https://...")
	fs.StringVar(&c.vpnConf, "vpn-conf", "", "path to a proxy config file (JSON)")
	fs.BoolVar(&c.vpnKillswitch, "vpn-killswitch", true, "block traffic instead of sending it directly if the proxy fails")
	fs.StringVar(&c.vpnDNS, "vpn-dns", "1.1.1.1:53", "secure DNS server to query over VPN tunnel")
	fs.BoolVar(&c.cloudflare, "cloudflare", false, "send traffic through the Cloudflare WARP app, which must be installed")
	fs.BoolVar(&c.warp, "warp", false, "same as -cloudflare")
	fs.StringVar(&c.gameNic, "game-nic", "", "adapter for game traffic (Valorant, CS2) (default: auto-detect mobile phone tether)")
	fs.StringVar(&c.mode, "mode", "aggregate", "balancing mode: aggregate (even multi-phone bonding), speed (proportional to peak), roundrobin")
	fs.Float64Var(&c.minWeight, "min-weight", 0.5, "lowest automatic weight of a working link (0.05-1.0)")
	fs.BoolVar(&c.fixTethers, "fix-tethers", true, "automatically detect and resolve IP collisions among multiple USB tethers")
}

func (c *common) nicsDetailed() ([]nics.Nic, []nics.Skip, error) {
	found, skipped, err := nics.DiscoverNicsDetailed(splitNames(c.include), c.weights)
	markPhones(found, splitNames(c.phones))
	return found, skipped, err
}

func splitNames(list string) (names []string) {
	for _, s := range strings.Split(list, ",") {
		if s = strings.TrimSpace(s); s != "" {
			names = append(names, s)
		}
	}
	return names
}

// markPhones adds the adapters named with -phone to the phones faster-net found by itself.
func markPhones(found []nics.Nic, phones []string) {
	for i := range found {
		for _, name := range phones {
			if strings.EqualFold(name, found[i].Name) {
				found[i].Phone = true
			}
		}
	}
}

func (c *common) nics() ([]nics.Nic, error) {
	nics, _, err := c.nicsDetailed()
	return nics, err
}

// setup opens the log file (if any) and the state dir.
func (c *common) setup() error {
	// Without admin (`socks`) there may be no state dir to make, e.g. the root-owned one on macOS.
	if err := state.Prepare(c.stateDir); err != nil && platform.IsAdmin() {
		return err
	}
	if c.logFile != "" {
		f, err := os.OpenFile(c.logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		logx.SetOutput(f)
		platform.RedirectStd(f)
	}
	return nil
}

// boot discovers adapters and starts the background loops: re-scan, 1s throughput sampling
// (which also drives auto-weights and the status file), and periodic stats printing.
func (c *common) boot(mode func() string) (*engine.Scheduler, *engine.Balancer, error) {
	if c.mtu < 1280 || c.mtu > 65535 {
		return nil, nil, fmt.Errorf("-mtu must be between 1280 and 65535, got %d", c.mtu)
	}
	if c.pprof != "" {
		if err := startPprof(c.pprof); err != nil {
			return nil, nil, err
		}
	}

	if c.fixTethers && platform.IsAdmin() {
		if actions, err := nics.DeconflictTethers(); err == nil && len(actions) > 0 {
			for _, act := range actions {
				logx.Printf("  %s\n", act)
			}
		}
	}

	nics, err := c.nics()
	if err != nil {
		return nil, nil, err
	}
	if len(nics) == 0 {
		return nil, nil, fmt.Errorf("no usable IPv4 adapters found (try: faster-net list)")
	}
	if c.cool < 0 || c.cool > engine.LimitMaxMbps {
		return nil, nil, fmt.Errorf("-phone-cool must be between 0 and %.0f Mbit/s, got %v", float64(engine.LimitMaxMbps), c.cool)
	}
	sched := engine.NewScheduler(nics)
	sched.SetAuto(c.auto && len(c.weights) == 0)
	bMode, ok := engine.ParseMode(c.mode)
	if !ok {
		return nil, nil, fmt.Errorf("-mode must be aggregate, speed, or roundrobin, got %q", c.mode)
	}
	sched.SetMode(bMode)
	sched.SetMinWeight(c.minWeight)
	if c.gameNic != "" {
		sched.SetGameNic(c.gameNic)
		logx.Printf("  Games (Valorant, CS2 and others) use %s\n", c.gameNic)
	} else {
		logx.Printf("  Games (Valorant, CS2 and others) use a USB phone if one is connected\n")
	}
	settings, err := state.LoadSettings(c.stateDir)
	if err != nil {
		logx.Printf("warning: %v (ignored)\n", err) // a bad settings file must not stop merging
	}
	sched.SetPhoneCooling(c.cooling.or(settings.PhoneCooling))
	sched.SetCoolRate(c.cool)
	sched.SetGameMode(settings.GameMode)
	if check, err := settings.Check(); err != nil {
		logx.Printf("warning: %v (using Cloudflare and Google)\n", err)
	} else {
		sched.SetInternetCheck(check)
	}
	if limits, err := state.LoadLimits(c.stateDir); err != nil {
		logx.Printf("warning: %v (ignored)\n", err) // a bad limits file must not stop merging
	} else {
		sched.SetLimits(limits)
	}

	for _, n := range nics {
		logx.Printf("  + %s\n", describeNic(n))
	}
	if len(nics) == 1 {
		logx.Printf("  note: only one adapter found, nothing to aggregate yet\n")
	}

	bal := engine.NewBalancer(sched)
	live := &liveSettings{dir: c.stateDir, sched: sched, bal: bal, fixedMode: c.mode != "aggregate"}
	live.apply()
	v6, ok := engine.ParseV6Mode(c.ipv6)
	if !ok {
		return nil, nil, fmt.Errorf(`-ipv6 must be auto, on or off, got %q`, c.ipv6)
	}
	bal.SetV6Mode(v6)

	if c.cloudflare || c.warp {
		logx.Printf("  ⚡ [Cloudflare Integration] Initializing Cloudflare WARP proxy on 127.0.0.1:40000...\n")
		ensureCloudflareProxyReady()
		c.vpnURL = "socks5://127.0.0.1:40000"
		c.vpnKillswitch = false
	}

	var vpnCfg *vpn.Config
	if c.vpnURL != "" {
		var err error
		vpnCfg, err = vpn.ParseURL(c.vpnURL)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid -vpn argument: %w", err)
		}
	} else if c.vpnConf != "" {
		var err error
		vpnCfg, err = vpn.LoadConfigFile(c.vpnConf)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid -vpn-conf argument: %w", err)
		}
	} else if defConf := vpn.FindDefaultConfigFile(".", c.stateDir); defConf != "" {
		if cfg, err := vpn.LoadConfigFile(defConf); err == nil {
			vpnCfg = cfg
			logx.Printf("  loaded default VPN config from %s\n", defConf)
		}
	}

	if vpnCfg != nil {
		if err := vpnCfg.Unsupported(); err != nil {
			return nil, nil, err
		}
		vpnCfg.Killswitch = c.vpnKillswitch
		if c.vpnDNS != "" {
			vpnCfg.DNS = c.vpnDNS
		}
		vpnMgr := vpn.NewManager(vpnCfg)
		bal.SetVPN(vpnMgr)
		logx.Printf("  Proxy: %s\n", vpnMgr.StatusSummary())
	}

	since := time.Now()
	go sched.RunProbes(nil)
	go func() {
		for range time.Tick(c.rescan) {
			if ns, err := c.nics(); err == nil {
				sched.Update(ns)
			}
		}
	}()
	go func() {
		last := time.Now()
		for now := range time.Tick(time.Second) {
			sched.Tick(now.Sub(last))
			last = now
			checkVPNMarker(c.stateDir, bal)
			live.apply()
			if mode != nil {
				if m := mode(); m != "" {
					vpnSummary := ""
					vpnActive, vpnState := false, ""
					if bal.VPN != nil {
						vpnSummary = bal.VPN.StatusSummary()
						vpnActive = bal.VPN.IsActive()
						vpnState = bal.VPN.State()
					}
					state.Write(c.stateDir, state.Status{
						PID:          os.Getpid(),
						Mode:         m,
						V6:           bal.V6State(),
						Since:        since,
						Updated:      now,
						NICs:         sched.Snapshot(),
						VPN:          vpnSummary,
						VPNActive:    vpnActive,
						VPNState:     vpnState,
						OverflowMbps: sched.Overflow(),
						BondingMode:  sched.Mode().String(),
					})
				}
			}
		}
	}()
	if c.stats > 0 {
		go func() {
			for range time.Tick(c.stats) {
				logx.Printf("--- %s\n%s", time.Now().Format("15:04:05"), formatNICs(sched.Snapshot()))
			}
		}()
	}
	return sched, bal, nil
}

func describeNic(n nics.Nic, aliases ...map[string]string) string {
	s := n.Name
	if len(aliases) != 0 {
		s = state.AdapterLabel(s, aliases[0])
	}
	if n.Desc != "" {
		s += " [" + n.Desc + "]"
	}
	if n.IP != nil {
		s += "  v4 " + n.IP.String()
	}
	if n.IP6 != nil {
		s += "  v6 " + n.IP6.String()
	}
	if n.Phone {
		s += "  (phone hotspot)"
	}
	return s
}

func formatNICs(snap []engine.SlotStats, aliases ...map[string]string) string {
	var sb strings.Builder
	for _, s := range snap {
		gone := ""
		if !s.Present {
			gone = " (gone)"
		}
		// "link" is the adapter's total traffic by any app (Windows' counters); "via faster-net" is the
		// part faster-net relayed. Apps that bind to adapters directly (qBittorrent) only show in "link".
		lim := ""
		if s.LimitMbps > 0 {
			lim = "  limit " + limitPhrase(s.LimitMbps)
		}
		if s.Phone {
			lim += "  phone"
		}
		if s.CoolMbps > 0 {
			lim += "  cooling at " + limitPhrase(s.CoolMbps)
		}
		if s.Priority != "" && s.Priority != "always" {
			lim = "  [" + strings.ToUpper(s.Priority) + "]" + lim
		}
		name := s.Name
		if len(aliases) != 0 {
			name = state.AdapterLabel(name, aliases[0])
		}
		fmt.Fprintf(&sb, "%-14s v4 %-11s v6 %-11s link down %6.1f up %5.1f Mbit/s  via faster-net %6.1f  active %3d  total %5d  w %.2f/%.2f  failed %d%s%s\n",
			name, s.State, s.State6, s.LinkIn*8/1e6, s.LinkOut*8/1e6, (s.RateIn+s.RateOut)*8/1e6, s.Active, s.Total, s.Weight, s.Weight6, s.Failed, lim, gone)
	}
	return sb.String()
}

// Set at build time: -X main.version=... and, for the windowless tray build, -X main.defaultCmd=tray.
var (
	version    = "v3.0.0"
	defaultCmd = ""
)

func main() {
	var cmd string
	var args []string
	switch {
	case len(os.Args) >= 2:
		cmd, args = os.Args[1], os.Args[2:]
	case defaultCmd != "":
		cmd = defaultCmd
	default:
		// Default to system-wide bonding mode when double-clicked or executed with no arguments
		cmd = "run"
	}
	switch cmd {
	case "help", "-h", "--help", "-help":
		fmt.Fprint(os.Stderr, usage)
		if platform.IsDoubleClicked() {
			pauseExit()
		}
		return
	case "version":
		fmt.Println("FasterNet", version)
	case "install", "uninstall":
		if err := platform.Install(cmd == "uninstall"); err != nil {
			die(err)
		}
	case "autostart":
		if len(args) != 1 || (args[0] != "on" && args[0] != "off" && args[0] != "status") {
			fmt.Fprintln(os.Stderr, "usage: faster-net autostart on|off|status")
			os.Exit(2)
		}
		if err := platform.Autostart(args[0]); err != nil {
			die(err)
		}
	case "_icon": // build helper: writes the tray icon as an .ico
		if len(args) != 1 {
			os.Exit(2)
		}
		if err := os.WriteFile(args[0], icon.ICO(true), 0o644); err != nil {
			die(err)
		}
	case "tray":
		cmdTray(args)
	case "run":
		cmdRun(args)
	case "on", "off", "quit":
		cmdControl(cmd, args)
	case "status":
		cmdStatus(args)
	case "limit":
		cmdLimit(args)
	case "vpn":
		cmdVPN(args)
	case "tethers":
		cmdTethers(false)
	case "fix-tethers":
		cmdTethers(true)
	case "hotspot":
		cmdHotspot(args)
	case "internet-check":
		cmdInternetCheck(args)
	case "alias":
		cmdAlias(args)
	case "update-check":
		cmdUpdateCheck(args)
	case "socks":
		cmdSocks(args)
	case "list":
		cmdList(args)
	case "app", "gui", "dashboard":
		cmdApp(args)
	case "download", "dl":
		cmdDownload(args)
	case "priority":
		cmdPriority(args)
	case "overflow":
		cmdOverflow(args)
	case "mode":
		cmdMode(args)
	case "bypass":
		cmdBypass(args)
	case "cleanup":
		cmdCleanup()
	default:
		fmt.Fprint(os.Stderr, usage)
		if platform.IsDoubleClicked() {
			pauseExit()
		}
		os.Exit(2)
	}
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	if !platform.HasConsole() {
		platform.ShowError(err.Error())
	} else if platform.IsDoubleClicked() {
		pauseExit()
	}
	os.Exit(1)
}

func pauseExit() {
	fmt.Println("\nPress Enter to exit...")
	var b [1]byte
	os.Stdin.Read(b[:])
}

func cmdList(args []string) {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	var c common
	c.register(fs)
	fs.Parse(args)
	nics, skipped, err := c.nicsDetailed()
	if err != nil {
		die(err)
	}
	if len(nics) == 0 {
		fmt.Println("No usable adapters found.")
	}
	prefs, _ := state.LoadTrayPreferences(c.stateDir)
	for _, n := range nics {
		fmt.Printf("USE   %s  (index %d)\n", describeNic(n, prefs.Aliases), n.Index)
	}
	for _, s := range skipped {
		fmt.Printf("skip  %s: %s\n", state.AdapterLabel(s.Name, prefs.Aliases), s.Reason)
	}
	if platform.IsDoubleClicked() {
		pauseExit()
	}
}

func cmdSocks(args []string) {
	fs := flag.NewFlagSet("socks", flag.ExitOnError)
	var c common
	c.register(fs)
	listen := fs.String("listen", "127.0.0.1:1080", "SOCKS5 listen address")
	fs.Parse(args)
	if err := c.setup(); err != nil {
		die(err)
	}
	_, bal, err := c.boot(nil)
	if err != nil {
		die(err)
	}
	ln, err := net.Listen("tcp4", *listen)
	if err != nil {
		die(err)
	}
	logx.Printf("faster-net SOCKS5 listening on %s\n", *listen)
	die(engine.ServeSocks5(ln, bal))
}

func cmdRun(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	var c common
	c.register(fs)
	hidden := fs.Bool("hidden", false, "when elevating, hide the new console window")
	crashAfter := fs.Duration("crash-after", 0, "test only: exit abruptly (no cleanup) after this long")
	runFor := fs.Duration("for", 0, "turn off automatically after this long (0 = until stopped)")
	fs.Parse(args)

	if !platform.IsAdmin() {
		// Re-run elevated, handing over where to log and keep state.
		child := append([]string{"run"}, args...)
		child = append(child, "-state-dir", c.stateDir)
		state.Prepare(c.stateDir) // as this user, so `faster-net off` can still drop markers in it
		if err := platform.RelaunchElevated(child, *hidden); err != nil {
			die(fmt.Errorf("could not start elevated: %w", err))
		}
		fmt.Println("Approve the UAC prompt. System-wide mode runs in the new window; `faster-net off` turns it off.")
		return
	}
	if !platform.SingleInstance() {
		fmt.Println("faster-net is already running (check the system tray, or run `faster-net off`).")
		if platform.IsDoubleClicked() {
			pauseExit()
		}
		return
	}
	if err := c.setup(); err != nil {
		die(err)
	}
	if err := platform.CheckDriver(); err != nil {
		die(err)
	}
	defer nics.RestoreTethers()
	state.TakeMarker(c.stateDir, "off") // drop a stale marker

	sched, bal, err := c.boot(func() string { return "system-wide" })
	if err != nil {
		die(err)
	}
	t := tun.New(bal)
	t.MTU = c.mtu
	if err := t.On(); err != nil {
		die(err)
	}
	logx.Printf("FasterNet v3.0 is ON: all IPv4 traffic is balanced across the adapters above. Ctrl+C or `faster-net off` to stop.\n")

	dlMgr := downloader.NewManager("", func() []nics.Nic {
		ns, _ := c.nics()
		return ns
	})
	dlServer, _ := downloader.StartServer("127.0.0.1:42424", dlMgr)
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

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	var crash, timeUp <-chan time.Time
	if *crashAfter > 0 {
		crash = time.After(*crashAfter)
	}
	if *runFor > 0 {
		timeUp = time.After(*runFor)
	}
	poll := time.NewTicker(300 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-sig:
		case <-timeUp:
		case <-crash:
			os.Exit(3) // simulates a crash: no teardown runs
		case <-poll.C:
			checkVPNMarker(c.stateDir, bal)
			if req, ok := state.TakeAlias(c.stateDir); ok {
				if err := state.SetAlias(c.stateDir, req.Adapter, req.Alias); err != nil {
					logx.Printf("warning: saving alias: %v\n", err)
				}
			}
			if req, ok := state.TakeCheck(c.stateDir); ok {
				if err := setCheck(c.stateDir, sched, req); err != nil {
					logx.Printf("warning: internet check: %v\n", err)
				}
			}
			if req, ok := state.TakeLimit(c.stateDir); ok {
				sched.SetLimit(req.Adapter, req.Mbps)
				if err := state.SaveLimits(c.stateDir, sched.Limits()); err != nil {
					logx.Printf("warning: saving speed limits: %v\n", err)
				}
			}
			if !state.TakeMarker(c.stateDir, "off") && !state.TakeMarker(c.stateDir, "quit") {
				continue
			}
		}
		break
	}
	t.Close()
	state.Clear(c.stateDir)
	nics.RestoreTethers()
	logx.Printf("FasterNet v3.0 is OFF.\n")
	if platform.IsDoubleClicked() {
		pauseExit()
	}
}

// cmdControl implements `on`, `off` and `quit` against a running tray/run instance.
func cmdControl(name string, args []string) {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	dir := fs.String("state-dir", state.DefaultDir(), "state directory")
	fs.Parse(args)
	if !platform.InstanceRunning() {
		if name == "off" || name == "quit" {
			fmt.Println("FasterNet is not running (already off).")
			return
		}
		die(fmt.Errorf("FasterNet is not running; start it with `faster-net tray`"))
	}
	_, wasOn := state.Read(*dir)
	if err := state.SendMarker(*dir, name); err != nil {
		die(err)
	}
	want := name == "on"
	for i := 0; i < 60; i++ {
		time.Sleep(150 * time.Millisecond)
		_, on := state.Read(*dir)
		switch {
		case name == "on" && on == want:
			fmt.Println("FasterNet v3.0 is ON.")
			return
		case name != "on" && !on:
			fmt.Println("FasterNet v3.0 is OFF.")
			return
		}
	}
	_ = wasOn
	die(fmt.Errorf("sent %q but it did not take effect (does this instance support it? run: faster-net tray)", name))
}

func cmdStatus(args []string) {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	dir := fs.String("state-dir", state.DefaultDir(), "state directory")
	waybar := fs.Bool("waybar", false, "print one line of JSON for a waybar custom module")
	fs.Parse(args)
	st, on := state.Read(*dir)
	if *waybar {
		fmt.Println(waybarJSON(st, on))
		return
	}
	if !on {
		fmt.Println("FasterNet v3.0 is OFF.")
		return
	}
	fmt.Printf("FasterNet v3.0 is ON (%s, pid %d, up %s)\nIPv6: %s\n", st.Mode, st.PID, time.Since(st.Since).Truncate(time.Second), st.V6)
	if st.VPN != "" {
		fmt.Printf("Proxy: %s\n", st.VPN)
	}
	prefs, _ := state.LoadTrayPreferences(*dir)
	fmt.Print(formatNICs(st.NICs, prefs.Aliases))
	if platform.IsDoubleClicked() {
		pauseExit()
	}
}

func cmdVPN(args []string) {
	if len(args) == 0 {
		fmt.Println("usage: faster-net vpn on [proxy] | off | status")
		os.Exit(2)
	}
	sub := args[0]
	fs := flag.NewFlagSet("vpn", flag.ExitOnError)
	dir := fs.String("state-dir", state.DefaultDir(), "state directory")
	fs.Parse(args[1:])

	switch sub {
	case "status":
		st, on := state.Read(*dir)
		if !on {
			fmt.Println("faster-net is not running.")
			return
		}
		if st.VPN == "" {
			fmt.Println("No proxy is set up.")
			return
		}
		fmt.Printf("Proxy: %s\n", st.VPN)
	case "on":
		if !platform.InstanceRunning() {
			die(fmt.Errorf("faster-net is not running; start it first with `faster-net run` or `faster-net tray`"))
		}
		if fs.NArg() > 0 {
			target := fs.Arg(0)
			cfg, err := vpn.ParseURL(target)
			if err == nil {
				err = cfg.Unsupported()
			}
			if err != nil {
				die(err)
			}
			cfgPath := filepath.Join(*dir, "ctl", "vpn_config.txt")
			os.MkdirAll(filepath.Join(*dir, "ctl"), 0o755)
			os.WriteFile(cfgPath, []byte(target), 0o666)
		} else if st, on := state.Read(*dir); on && st.VPN == "" {
			die(fmt.Errorf("no proxy is set up; name one, for example: faster-net vpn on socks5://host:1080"))
		}
		if err := state.SendMarker(*dir, "vpn_on"); err != nil {
			die(err)
		}
		fmt.Println("Asked FasterNet to use the proxy. Check it with: faster-net vpn status")
	case "off":
		if !platform.InstanceRunning() {
			fmt.Println("faster-net is not running.")
			return
		}
		if err := state.SendMarker(*dir, "vpn_off"); err != nil {
			die(err)
		}
		fmt.Println("Asked FasterNet to stop using the proxy.")
	default:
		fmt.Println("usage: faster-net vpn on [proxy] | off | status")
		os.Exit(2)
	}
}

func checkVPNMarker(stateDir string, bal *engine.Balancer) {
	if bal == nil {
		return
	}
	cfgFile := filepath.Join(stateDir, "ctl", "vpn_config.txt")
	if data, err := os.ReadFile(cfgFile); err == nil && len(data) > 0 {
		os.Remove(cfgFile)
		target := strings.TrimSpace(string(data))
		if cfg, err := vpn.ParseURL(target); err == nil && cfg.Unsupported() == nil {
			cfg.Enabled = true
			if bal.VPN == nil {
				bal.SetVPN(vpn.NewManager(cfg))
			} else if mgr, ok := bal.VPN.(*vpn.Manager); ok {
				mgr.UpdateConfig(cfg)
			}
		}
	}
	if state.TakeMarker(stateDir, "vpn_on") {
		if bal.VPN != nil {
			bal.VPN.SetActive(true)
		}
	}
	if state.TakeMarker(stateDir, "vpn_off") {
		if bal.VPN != nil {
			bal.VPN.SetActive(false)
		}
	}
}

func cmdTethers(fix bool) {
	if fix && !platform.IsAdmin() {
		if err := platform.RelaunchElevated([]string{"fix-tethers"}, false); err != nil {
			die(err)
		}
		return
	}

	if fix {
		fmt.Println("De-conflicting USB phone tethering adapters...")
		actions, err := nics.DeconflictTethers()
		if err != nil {
			die(err)
		}
		if len(actions) == 0 {
			fmt.Println("No tether conflicts detected or modifications needed.")
		} else {
			for _, act := range actions {
				fmt.Println(act)
			}
			fmt.Println("All tether adapters successfully de-conflicted and isolated.")
		}
		return
	}

	tethers, err := nics.DetectTethers()
	if err != nil {
		die(err)
	}
	if len(tethers) == 0 {
		fmt.Println("No USB phone tethering devices detected.")
		fmt.Println("Plug in your Android/iPhone devices via USB and enable USB Tethering.")
		return
	}

	fmt.Printf("Detected %d USB phone tether device(s):\n", len(tethers))
	conflicts := 0
	for _, t := range tethers {
		status := "OK"
		if t.Conflicted {
			status = "CONFLICT (same IP or gateway as another phone)"
			conflicts++
		}
		fmt.Printf("  • %-16s [%s]\n", t.Name, t.Desc)
		fmt.Printf("    IP: %-15s Gateway: %-15s Subnet: %-15s Status: %s\n", t.IP, t.Gateway, t.Subnet, status)
	}

	if conflicts > 0 {
		fmt.Printf("\n⚠️  Detected %d conflicting phone tether(s). Run `faster-net fix-tethers` or launch `faster-net run` to resolve automatically.\n", conflicts)
	} else {
		fmt.Println("\nAll phone tethers are ready for multi-WAN bonding!")
	}
	if platform.IsDoubleClicked() {
		pauseExit()
	}
}

// cmdLimit lists the saved caps, or sets one. A running instance gets the change through a marker
// file and saves it; with nothing running, limits.json is updated directly so the next start picks
// it up.
func cmdLimit(args []string) {
	fs := flag.NewFlagSet("limit", flag.ExitOnError)
	dir := fs.String("state-dir", state.DefaultDir(), "state directory")
	fs.Parse(args)
	rest := fs.Args()

	if len(rest) == 0 {
		limits, err := state.LoadLimits(*dir)
		if err != nil {
			die(err)
		}
		if len(limits) == 0 {
			fmt.Println("No speed limits set.")
			return
		}
		names := make([]string, 0, len(limits))
		for name := range limits {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Printf("%-14s %s\n", name, limitPhrase(limits[name]))
		}
		return
	}
	if len(rest) != 2 {
		fmt.Fprintln(os.Stderr, "usage: faster-net limit <adapter> <Mbit/s>   (0, off or unlimited removes the cap)")
		os.Exit(2)
	}
	name := strings.TrimSpace(rest[0])
	mbitPerSec, err := engine.ParseLimit(rest[1])
	if err != nil {
		die(err)
	}
	live, err := limitApply(*dir, name, mbitPerSec, platform.InstanceRunning(), limitWait)
	if err != nil {
		die(err)
	}
	if live {
		fmt.Printf("%s: %s.\n", name, limitPhrase(mbitPerSec))
	} else {
		fmt.Printf("%s: %s. It takes effect the next time faster-net starts.\n", name, limitPhrase(mbitPerSec))
	}
}

// limitWait is how long `faster-net limit` waits for a running instance to apply and save the cap.
var limitWait = 4 * time.Second

// limitApply saves a cap. With a running instance the request goes through ctl/ and the instance
// applies it and saves limits.json; with nothing running this writes limits.json itself, so the
// next start picks it up. It reports whether a running instance applied it.
func limitApply(dir, name string, mbitPerSec float64, running bool, wait time.Duration) (live bool, err error) {
	if !running {
		limits, err := state.LoadLimits(dir)
		if err != nil {
			return false, err
		}
		if mbitPerSec <= 0 {
			delete(limits, name)
		} else {
			limits[name] = mbitPerSec
		}
		return false, state.SaveLimits(dir, limits)
	}
	if err := state.SendLimit(dir, state.LimitRequest{Adapter: name, Mbps: mbitPerSec}); err != nil {
		return true, err
	}
	// The instance applies it within a second and saves limits.json; wait for that as proof.
	deadline := time.Now().Add(wait)
	for {
		if limits, err := state.LoadLimits(dir); err == nil {
			got, set := limits[name]
			if (mbitPerSec <= 0 && !set) || (set && got == mbitPerSec) {
				return true, nil
			}
		}
		if time.Now().After(deadline) {
			return true, fmt.Errorf("sent the limit, but the running instance did not apply it")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func limitPhrase(mbitPerSec float64) string {
	if mbitPerSec <= 0 {
		return "unlimited"
	}
	return strconv.FormatFloat(mbitPerSec, 'f', -1, 64) + " Mbit/s"
}

func cmdCleanup() {
	if !platform.IsAdmin() {
		if err := platform.RelaunchElevated([]string{"cleanup"}, false); err != nil {
			die(err)
		}
		return
	}
	tun.CleanupStale()
	nics.RestoreTethers()
	fmt.Println("done.")
}

func ensureCloudflareProxyReady() {
	c, err := net.DialTimeout("tcp", "127.0.0.1:40000", 300*time.Millisecond)
	if err == nil {
		c.Close()
		logx.Printf("  Cloudflare WARP is answering on 127.0.0.1:40000\n")
		return
	}
	warpPath := "warp-cli"
	if _, err := exec.LookPath("warp-cli"); err != nil {
		alt := `C:\Program Files\Cloudflare\Cloudflare WARP\warp-cli.exe`
		if _, err := os.Stat(alt); err == nil {
			warpPath = alt
		}
	}
	logx.Printf("  ⚡ [Cloudflare WARP] Configuring Cloudflare proxy on port 40000...\n")
	_ = exec.Command(warpPath, "mode", "proxy").Run()
	_ = exec.Command(warpPath, "connect").Run()
	for i := 0; i < 15; i++ {
		time.Sleep(200 * time.Millisecond)
		if c, err := net.DialTimeout("tcp", "127.0.0.1:40000", 200*time.Millisecond); err == nil {
			c.Close()
			logx.Printf("  Cloudflare WARP is answering on 127.0.0.1:40000\n")
			return
		}
	}
	logx.Printf("  warning: Cloudflare WARP proxy on 127.0.0.1:40000 did not respond; ensure Cloudflare WARP is running.\n")
}

// rememberDownloads lists the downloads that were unfinished when FasterNet was closed. Only the copy
// that owns the dashboard's port does this, so no two copies work on the same file.
func rememberDownloads(m *downloader.Manager) {
	m.KeepIn(filepath.Join(state.DefaultDir(), "downloads"), downloader.SaveDirs()...)
}

func cmdDownload(args []string) {
	if len(args) < 1 {
		fmt.Println("usage: faster-net download <url> [destination_folder]")
		return
	}
	rawURL := args[0]
	destDir := ""
	if len(args) >= 2 {
		destDir = args[1]
	}

	var c common
	c.weights = weightFlags{}

	mgr := downloader.NewManager(destDir, func() []nics.Nic {
		ns, _ := c.nics()
		return ns
	})

	// The same command again goes on where the last one stopped.
	mgr.KeepIn(filepath.Join(state.DefaultDir(), "downloads-terminal"))
	var task *downloader.Task
	for _, t := range mgr.GetTasks() {
		if t.URL == rawURL && mgr.Resume(t.ID) {
			task = mgr.GetTask(t.ID)
			fmt.Printf("Going on at %.0f%%: %s\n", t.Progress, t.Filename)
			break
		}
	}
	if task == nil {
		var err error
		if task, err = mgr.Start(rawURL, "", destDir, "", ""); err != nil {
			die(err)
		}
	}

	fmt.Printf("⚡ [FasterNet Turbo] Initiating dynamic multi-WAN parallel download...\n")
	fmt.Printf("URL: %s\n\n", rawURL)

	for {
		time.Sleep(250 * time.Millisecond)
		task = mgr.GetTask(task.ID)
		switch task.Status {
		case "probing":
			fmt.Printf("\rProbing headers and server byte-range support...")
		case "downloading":
			mbDone := float64(task.DoneBytes) / (1024 * 1024)
			mbTotal := float64(task.TotalBytes) / (1024 * 1024)
			var etaStr string
			if task.ETASeconds > 0 {
				etaStr = fmt.Sprintf("ETA: %ds", task.ETASeconds)
			}
			blockStr := ""
			if task.TotalBlocks > 0 {
				blockStr = fmt.Sprintf("[%d/%d blocks] ", task.DoneBlocks, task.TotalBlocks)
			}
			fmt.Printf("\r[%.1f%%] %.1f MB / %.1f MB | %sSpeed: %.2f MB/s (%.1f Mbps) | %s   ",
				task.Progress, mbDone, mbTotal, blockStr, task.SpeedMBs, task.SpeedMBs*8, etaStr)
		case "completed":
			mbTotal := float64(task.TotalBytes) / (1024 * 1024)
			fmt.Printf("\n\n✅ Download completed successfully!\n")
			fmt.Printf("Saved to: %s (%.1f MB)\n", task.DestPath, mbTotal)
			if len(task.AdapterStats) > 0 {
				fmt.Println("Multi-WAN Bandwidth Distribution:")
				for name, bytes := range task.AdapterStats {
					mb := float64(bytes) / (1024 * 1024)
					pct := 0.0
					if task.TotalBytes > 0 {
						pct = (float64(bytes) / float64(task.TotalBytes)) * 100.0
					}
					fmt.Printf("  • %-16s: %.1f MB (%.1f%%)\n", name, mb, pct)
				}
			}
			return
		case "error":
			fmt.Printf("\n\n❌ Download failed: %s\nRun the same command again to go on.\n", task.Error)
			os.Exit(1)
		case "cancelled":
			fmt.Printf("\n\n⚠️ Download cancelled.\n")
			return
		}
	}
}

func cmdApp(args []string) {
	fs := flag.NewFlagSet("app", flag.ExitOnError)
	var c common
	c.register(fs)
	fs.Parse(args)

	// Check if port 42424 is already answering
	conn, err := net.DialTimeout("tcp", "127.0.0.1:42424", 200*time.Millisecond)
	if err == nil {
		conn.Close()
		platform.OpenDesktopApp()
		return
	}

	// Try starting tray in background if not already running
	if !platform.InstanceRunning() {
		wait := 150 // up to 15 seconds: starting can take a while with phones connected
		if err := platform.RelaunchTray([]string{"tray"}, true); err != nil {
			wait = 0 // the user said no to administrator rights
		}
		for i := 0; i < wait; i++ {
			time.Sleep(100 * time.Millisecond)
			if c, err := net.DialTimeout("tcp", "127.0.0.1:42424", 100*time.Millisecond); err == nil {
				c.Close()
				platform.OpenDesktopApp()
				return
			}
		}
	}

	// If tray didn't start or couldn't elevate, host the web dashboard server directly!
	dlMgr := downloader.NewManager("", func() []nics.Nic {
		ns, _, _ := nics.DiscoverNicsDetailed(nil, nil)
		return ns
	})
	srv, err := downloader.StartServer("127.0.0.1:42424", dlMgr)
	if err != nil {
		die(err)
	}
	defer srv.Close()
	rememberDownloads(dlMgr)

	platform.OpenDesktopApp()

	// Keep server running in background
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
}
