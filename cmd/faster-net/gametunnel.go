package main

import (
	"flag"
	"fmt"
	"os"

	"faster-net/internal/gametunnel"
	"faster-net/internal/state"
)

// cmdGameTunnel sets up the way round for games that a network blocks. A running FasterNet notices.
func cmdGameTunnel(args []string) {
	fs := flag.NewFlagSet("game-tunnel", flag.ExitOnError)
	dir := fs.String("state-dir", state.DefaultDir(), "state directory")
	fs.Parse(args)
	what := "status"
	if fs.NArg() > 0 {
		what = fs.Arg(0)
	}
	if what == "status" {
		cfg, err := state.LoadSpeedifyConfig(*dir)
		if err != nil {
			die(err)
		}
		switch st, on := state.Read(*dir); {
		case !cfg.GameTunnel:
			fmt.Println("The game tunnel is off.")
		case !on:
			fmt.Println("The game tunnel is on, and starts with merging.")
		default:
			fmt.Println("The game tunnel is on:", st.GameTunnel)
		}
		return
	}
	if err := setGameTunnel(*dir, what); err != nil {
		die(err)
	}
	fmt.Println("Saved.")
}

// setGameTunnel takes "on", "off" or the path of a WireGuard file, which also switches it on.
func setGameTunnel(dir, what string) error {
	if what != "on" && what != "off" {
		b, err := os.ReadFile(what)
		if err != nil {
			return err
		}
		if _, err := gametunnel.Parse(string(b)); err != nil {
			return fmt.Errorf("%s is not a usable WireGuard file: %w", what, err)
		}
		if err := state.SaveGameTunnel(dir, b); err != nil {
			return err
		}
	} else if _, err := gametunnel.Load(state.GameTunnelPath(dir)); what == "on" && err != nil {
		return fmt.Errorf("set it up first: faster-net game-tunnel <file.conf>")
	}
	cfg, err := state.LoadSpeedifyConfig(dir)
	if err != nil {
		return err
	}
	cfg.GameTunnel = what != "off"
	return state.SaveSpeedifyConfig(dir, cfg)
}
