package state

import (
	"slices"
	"testing"
)

func TestBypassSortsWhatTheUserTyped(t *testing.T) {
	var c SpeedifyConfig
	for _, s := range []string{"Example.com", "*.shop.example", "8443", "203.0.113.7", "203.0.113.0/24", "2001:db8::1", "example.com"} {
		if err := c.AddBypass(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	if !slices.Equal(c.BypassDomains, []string{"example.com", "*.shop.example"}) || !slices.Equal(c.BypassPorts, []int{8443}) ||
		!slices.Equal(c.BypassIPs, []string{"203.0.113.7", "203.0.113.0/24", "2001:db8::1"}) {
		t.Fatalf("%+v", c)
	}
	for _, s := range []string{"", "70000", "0", "hello", "https://example.com/x", "a b.com"} {
		if c.AddBypass(s) == nil {
			t.Errorf("%q was accepted", s)
		}
	}
	for _, s := range []string{"EXAMPLE.com", "*.shop.example", "8443", "203.0.113.7", "203.0.113.0/24", "2001:db8::1"} {
		c.RemoveBypass(s)
	}
	if len(c.BypassDomains)+len(c.BypassIPs)+len(c.BypassPorts) != 0 {
		t.Fatalf("left: %+v", c)
	}
}
