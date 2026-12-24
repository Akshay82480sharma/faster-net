package main

import (
	"flag"
	"fmt"
	"os"

	"faster-net/internal/state"
)

// cmdUpdateCheck saves the tray's Check For Updates choice without the tray. A tray that is already running picks it up at its next start.
func cmdUpdateCheck(args []string) {
	fs := flag.NewFlagSet("update-check", flag.ExitOnError)
	dir := fs.String("state-dir", state.DefaultDir(), "state directory")
	fs.Parse(args)
	if fs.NArg() != 1 || (fs.Arg(0) != "on" && fs.Arg(0) != "off") {
		fmt.Fprintln(os.Stderr, "usage: faster-net update-check on|off")
		os.Exit(2)
	}
	if err := setUpdateCheck(*dir, fs.Arg(0) == "on"); err != nil {
		die(err)
	}
	fmt.Printf("Check For Updates is %s from the tray's next start.\n", fs.Arg(0))
}

// setUpdateCheck keeps the other settings; an unreadable settings.json is an error, not replaced.
func setUpdateCheck(dir string, on bool) error {
	s, err := state.LoadSettings(dir)
	if err != nil {
		return err
	}
	s.NoUpdateCheck = !on
	return state.SaveSettings(dir, s)
}
