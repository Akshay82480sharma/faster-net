package main

import (
	"flag"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHiddenTrayKeepsALog(t *testing.T) {
	if runtime.GOOS != "windows" {
		if hiddenLog("x") != nil {
			t.Fatal("the macOS passwordless rule only matches a bare tray")
		}
		return
	}
	dir := filepath.Join(t.TempDir(), "with space")
	fs := flag.NewFlagSet("tray", flag.ContinueOnError)
	var c common
	c.register(fs)
	if err := fs.Parse(hiddenLog(dir)); err != nil || c.logFile != filepath.Join(dir, "faster-net.log") || c.stats != 0 {
		t.Fatalf("%v, log %q, stats %v", err, c.logFile, c.stats)
	}
}
