package nics

import (
	"net"
	"testing"
)

func TestLinkCountersReadRealAdapter(t *testing.T) {
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		if _, _, ok := Octets(ifc.Index); !ok {
			t.Fatalf("could not read OS counters for %s (index %d)", ifc.Name, ifc.Index)
		}
		return
	}
	t.Skip("no up adapter")
}

func TestIsUSBTetherOrHardware(t *testing.T) {
	tests := []struct {
		desc string
		want bool
	}{
		{"Remote NDIS based Internet Sharing Device", true},
		{"Remote NDIS Compatible Device #2", true},
		{"Apple Mobile Device Ethernet", true},
		{"SAMSUNG Mobile USB Remote NDIS Network Device", true},
		{"Google Pixel USB Ethernet", true},
		{"Realtek PCIe GbE Family Controller", true},
		{"Intel(R) Ethernet Connection (7) I219-V", true},
		{"ASIX AX88179 USB 3.0 to Gigabit Ethernet Adapter", true},
		{"TP-Link USB 10/100/1000 LAN", true},
		{"Qualcomm Snapdragon X55 5G Mobile Broadband", true},
		{"Hyper-V Virtual Ethernet Adapter", false},
		{"Tailscale Tunnel", false},
		{"WireGuard Tunnel", false},
		{"OpenVPN TAP-Windows Adapter V9", false},
	}

	for _, tt := range tests {
		got := IsUSBTetherOrHardware(tt.desc)
		if got != tt.want {
			t.Errorf("IsUSBTetherOrHardware(%q) = %v, want %v", tt.desc, got, tt.want)
		}
	}
}

func TestDetectTethers(t *testing.T) {
	tethers, err := DetectTethers()
	if err != nil {
		t.Fatalf("DetectTethers failed: %v", err)
	}
	t.Logf("Found %d tether devices on system", len(tethers))
	for _, tet := range tethers {
		t.Logf("Tether: %s (%s) IP=%s GW=%s Conflicted=%v", tet.Name, tet.Desc, tet.IP, tet.Gateway, tet.Conflicted)
	}
}

func TestIsPhoneFindsAnIPhoneHotspot(t *testing.T) {
	for _, c := range []struct {
		ip   string
		bits int
		desc string
		want bool
	}{
		{"172.20.10.2", 28, "", true},                 // Personal Hotspot over Wi-Fi: only the address tells
		{"172.20.10.14", 28, "Wi-Fi", true},           // the last address of the /28
		{"", 0, "iPhone USB", true},                   // macOS, before DHCP
		{"", 0, "Apple Mobile Device Ethernet", true}, // Windows
		{"", 0, "ipheth", true},                       // Linux driver
		{"172.20.10.5", 16, "Wi-Fi", false},           // an office or campus network on 172.20.0.0/16
		{"172.20.10.5", 24, "Ethernet", false},        // a /24 that happens to sit there
		{"172.20.10.16", 28, "Wi-Fi", false},          // next door to the /28
		{"192.168.1.20", 24, "Wi-Fi", false},
		{"172.20.11.2", 28, "Ethernet", false},
		{"10.0.0.5", 8, "r8169", false},
		{"", 0, "", false},
	} {
		if got := isPhone(net.ParseIP(c.ip).To4(), c.bits, c.desc); got != c.want {
			t.Errorf("isPhone(%q, /%d, %q) = %v, want %v", c.ip, c.bits, c.desc, got, c.want)
		}
	}
}
