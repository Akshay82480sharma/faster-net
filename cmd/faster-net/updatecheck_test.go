package main

import (
	"testing"

	"faster-net/internal/state"
)

func TestSetUpdateCheckKeepsSettings(t *testing.T) {
	dir := t.TempDir()
	if err := state.SaveSettings(dir, state.Settings{PlainMenu: true}); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{false, true} {
		if err := setUpdateCheck(dir, on); err != nil {
			t.Fatal(err)
		}
		s, err := state.LoadSettings(dir)
		if err != nil || s.NoUpdateCheck == on || !s.PlainMenu {
			t.Fatalf("on=%v saved %+v, %v", on, s, err)
		}
	}
}
