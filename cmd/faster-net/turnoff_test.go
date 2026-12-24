package main

import (
	"os"
	"testing"

	"faster-net/internal/tun"
)

func TestNothingToReportOnceOff(t *testing.T) {
	if m := runMode(nil); m != "" {
		t.Errorf("before turning on: %q", m)
	}
	if m := runMode(tun.New(nil)); m != "" {
		t.Errorf("while off: %q", m)
	}
}

func TestReadable(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if !readable(w) {
		t.Error("a pipe that collects the output is readable")
	}
	w.Close()
	if readable(w) {
		t.Error("a closed one is not")
	}
}
