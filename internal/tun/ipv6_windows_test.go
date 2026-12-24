package tun

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestIPv6IsCapturedAgainAfterAPause(t *testing.T) {
	var ran []string
	has := false
	exists := errors.New("The object already exists.")
	run := func(name string, args ...string) error {
		line := strings.Join(args, " ")
		if strings.Contains(line, "add address") {
			if has {
				return exists
			}
			has = true
		}
		ran = append(ran, line)
		return nil
	}
	routes := func() int {
		return len(slices.DeleteFunc(slices.Clone(ran), func(s string) bool { return !strings.Contains(s, "add route") }))
	}
	hasAddr := func() bool { return has }
	for round := range 3 { // on, and on again after two pauses
		ran = nil
		captureIPv6("7", 9000, hasAddr, run)
		if routes() != len(routes6) {
			t.Fatalf("round %d: %d of %d routes: %v", round, routes(), len(routes6), ran)
		}
	}
	// The address can show up a moment after Windows was asked about it.
	asked := 0
	ran = nil
	captureIPv6("7", 9000, func() bool { asked++; return asked > 1 }, run)
	if routes() != len(routes6) {
		t.Error("a late address stopped the setup")
	}
	// Without an address the routes must not be made: they would swallow all IPv6 traffic.
	ran = nil
	captureIPv6("7", 9000, func() bool { return false }, func(n string, a ...string) error { return exists })
	if routes() != 0 {
		t.Error("routes without an address")
	}
}
