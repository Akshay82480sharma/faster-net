package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"faster-net/internal/engine"
	"faster-net/internal/state"
)

func cmdPriority(args []string) {
	fs := flag.NewFlagSet("priority", flag.ExitOnError)
	dir := fs.String("state-dir", state.DefaultDir(), "state directory")
	fs.Parse(args)
	rest := fs.Args()

	cfg, err := state.LoadSpeedifyConfig(*dir)
	if err != nil {
		die(fmt.Errorf("reading the settings: %w", err))
	}

	if len(rest) == 0 {
		fmt.Println("Connection priorities:")
		if len(cfg.Priorities) == 0 {
			fmt.Println("  (all adapters are set to 'always' by default)")
		} else {
			for name, prio := range cfg.Priorities {
				fmt.Printf("  %-20s : %s\n", name, strings.ToUpper(prio))
			}
		}
		fmt.Println("\nUsage: faster-net priority <adapter name> <always|secondary|backup|never>")
		return
	}

	if len(rest) < 2 {
		fmt.Fprintln(os.Stderr, "usage: faster-net priority <adapter name> <always|secondary|backup|never>")
		os.Exit(2)
	}

	adapterName := rest[0]
	prioStr := rest[1]
	prio, ok := engine.ParsePriority(prioStr)
	if !ok {
		die(fmt.Errorf("invalid priority %q: choose always, secondary, backup, or never", prioStr))
	}

	cfg.Priorities[adapterName] = prio.String()
	if err := state.SaveSpeedifyConfig(*dir, cfg); err != nil {
		die(fmt.Errorf("saving priority: %w", err))
	}

	fmt.Printf("✓ %s priority set to: %s\n", adapterName, strings.ToUpper(prio.String()))
}

func cmdOverflow(args []string) {
	fs := flag.NewFlagSet("overflow", flag.ExitOnError)
	dir := fs.String("state-dir", state.DefaultDir(), "state directory")
	fs.Parse(args)
	rest := fs.Args()

	cfg, err := state.LoadSpeedifyConfig(*dir)
	if err != nil {
		die(fmt.Errorf("reading the settings: %w", err))
	}

	if len(rest) == 0 {
		if cfg.OverflowMbps <= 0 {
			fmt.Println("Overflow Threshold: disabled (Secondary adapters only engage during heavy primary saturation).")
		} else {
			fmt.Printf("Overflow Threshold: %.1f Mbit/s (Secondary adapters engage when primary exceeds this speed).\n", cfg.OverflowMbps)
		}
		fmt.Println("Usage: faster-net overflow <speed in mbps>  (e.g. faster-net overflow 30)")
		return
	}

	mbps, err := strconv.ParseFloat(rest[0], 64)
	if err != nil || mbps < 0 {
		die(fmt.Errorf("enter a valid speed in Mbit/s (0 to disable), got %q", rest[0]))
	}

	cfg.OverflowMbps = mbps
	if err := state.SaveSpeedifyConfig(*dir, cfg); err != nil {
		die(fmt.Errorf("saving overflow threshold: %w", err))
	}

	if mbps == 0 {
		fmt.Println("✓ Overflow threshold disabled. Secondary adapters only engage on primary saturation.")
	} else {
		fmt.Printf("✓ Overflow threshold set to: %.1f Mbit/s\n", mbps)
	}
}

func cmdMode(args []string) {
	fs := flag.NewFlagSet("mode", flag.ExitOnError)
	dir := fs.String("state-dir", state.DefaultDir(), "state directory")
	fs.Parse(args)
	rest := fs.Args()

	cfg, err := state.LoadSpeedifyConfig(*dir)
	if err != nil {
		die(fmt.Errorf("reading the settings: %w", err))
	}

	if len(rest) == 0 {
		fmt.Printf("Current Bonding Mode: %s\n", strings.ToUpper(cfg.Mode))
		fmt.Println("Available modes:")
		fmt.Println("  speed      : faster links get more connections")
		fmt.Println("  aggregate  : shared out evenly (default)")
		fmt.Println("  streaming  : the least busy link gets the next connection")
		fmt.Println("  redundant  : the link with the fewest connections gets the next one; nothing is sent twice yet")
		fmt.Println("\nUsage: faster-net mode <speed|aggregate|streaming|redundant>")
		return
	}

	m, ok := engine.ParseMode(rest[0])
	if !ok {
		die(fmt.Errorf("invalid mode %q: choose speed, aggregate, streaming, or redundant", rest[0]))
	}

	cfg.Mode = m.String()
	if err := state.SaveSpeedifyConfig(*dir, cfg); err != nil {
		die(fmt.Errorf("saving mode: %w", err))
	}

	fmt.Printf("✓ Bonding mode set to: %s\n", strings.ToUpper(m.String()))
}

func cmdBypass(args []string) {
	fs := flag.NewFlagSet("bypass", flag.ExitOnError)
	dir := fs.String("state-dir", state.DefaultDir(), "state directory")
	fs.Parse(args)
	rest := fs.Args()

	cfg, err := state.LoadSpeedifyConfig(*dir)
	if err != nil {
		die(fmt.Errorf("reading the settings: %w", err))
	}

	if len(rest) == 0 || rest[0] == "list" {
		fmt.Println("Left alone by FasterNet (site names only work with `faster-net socks`):")
		fmt.Println("Domains:")
		if len(cfg.BypassDomains) == 0 {
			fmt.Println("  (default streaming presets: netflix.com, disneyplus.com, primevideo.com, etc.)")
		} else {
			for _, d := range cfg.BypassDomains {
				fmt.Printf("  - %s\n", d)
			}
		}
		if len(cfg.BypassIPs) > 0 {
			fmt.Println("IP Subnets:")
			for _, ip := range cfg.BypassIPs {
				fmt.Printf("  - %s\n", ip)
			}
		}
		if len(cfg.BypassPorts) > 0 {
			fmt.Println("Ports:")
			for _, p := range cfg.BypassPorts {
				fmt.Printf("  - %d\n", p)
			}
		}
		fmt.Println("\nUsage: faster-net bypass add <domain|ip|port>")
		fmt.Println("       faster-net bypass remove <domain|ip|port>")
		return
	}

	action := strings.ToLower(rest[0])
	if len(rest) < 2 {
		fmt.Fprintln(os.Stderr, "usage: faster-net bypass [add|remove] <domain|ip|port>")
		os.Exit(2)
	}
	target := rest[1]

	switch action {
	case "add":
		if port, err := strconv.Atoi(target); err == nil && port > 0 && port <= 65535 {
			cfg.BypassPorts = append(cfg.BypassPorts, port)
			fmt.Printf("✓ Added bypass port: %d\n", port)
		} else if strings.Contains(target, "/") || strings.Contains(target, ":") {
			cfg.BypassIPs = append(cfg.BypassIPs, target)
			fmt.Printf("✓ Added bypass IP/subnet: %s\n", target)
		} else {
			cfg.BypassDomains = append(cfg.BypassDomains, strings.ToLower(target))
			fmt.Printf("✓ Added bypass domain: %s\n", target)
		}
	case "remove", "rem", "del":
		if port, err := strconv.Atoi(target); err == nil {
			var kept []int
			for _, p := range cfg.BypassPorts {
				if p != port {
					kept = append(kept, p)
				}
			}
			cfg.BypassPorts = kept
			fmt.Printf("✓ Removed bypass port: %d\n", port)
		} else {
			var keptD, keptIP []string
			for _, d := range cfg.BypassDomains {
				if !strings.EqualFold(d, target) {
					keptD = append(keptD, d)
				}
			}
			for _, ip := range cfg.BypassIPs {
				if !strings.EqualFold(ip, target) {
					keptIP = append(keptIP, ip)
				}
			}
			cfg.BypassDomains, cfg.BypassIPs = keptD, keptIP
			fmt.Printf("✓ Removed bypass rule: %s\n", target)
		}
	default:
		die(fmt.Errorf("unknown action %q: choose add, remove, or list", action))
	}

	if err := state.SaveSpeedifyConfig(*dir, cfg); err != nil {
		die(fmt.Errorf("saving bypass configuration: %w", err))
	}
}
