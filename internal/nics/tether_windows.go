//go:build windows

package nics

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"faster-net/internal/logx"
)

type TetherInfo struct {
	Name       string
	Index      int
	Desc       string
	IP         string
	Gateway    string
	Subnet     string
	Conflicted bool
	Optimized  bool
}

var (
	tetherMu       sync.Mutex
	tetherRestore  []string // adapter names to restore back to DHCP on exit
	tetherStateDir = filepath.Join(os.TempDir(), "faster-net-tethers.txt")
)

// IsPhoneTether checks if an interface name or description matches mobile USB tethering hardware.
func IsPhoneTether(name, desc string) bool {
	combined := strings.ToLower(desc + " " + name)
	return strings.Contains(combined, "rndis") ||
		strings.Contains(combined, "remote ndis") ||
		strings.Contains(combined, "apple mobile") ||
		strings.Contains(combined, "iphone") ||
		strings.Contains(combined, "samsung mobile") ||
		strings.Contains(combined, "huawei") ||
		strings.Contains(combined, "qualcomm") ||
		strings.Contains(combined, "motorola") ||
		strings.Contains(combined, "xiaomi") ||
		strings.Contains(combined, "oneplus") ||
		strings.Contains(combined, "pixel") ||
		strings.Contains(combined, "tether") ||
		strings.Contains(combined, "cdc ncm")
}

// DetectTethers scans all network interfaces and identifies USB tethering devices (Android, iPhone, etc.).
func DetectTethers() ([]TetherInfo, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	infos, _ := adapterInfos()

	var tethers []TetherInfo
	ipCount := make(map[string]int)

	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		ai, ok := infos[ifc.Index]
		if !ok {
			continue
		}

		if !IsPhoneTether(ifc.Name, ai.desc) {
			continue
		}

		var ip4, mask string
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok {
				if v4 := ipn.IP.To4(); v4 != nil && !v4.IsLinkLocalUnicast() {
					ip4 = v4.String()
					mask = net.IP(ipn.Mask).String()
					break
				}
			}
		}

		if ip4 != "" {
			ipCount[ip4]++
		}

		tethers = append(tethers, TetherInfo{
			Name:    ifc.Name,
			Index:   ifc.Index,
			Desc:    ai.desc,
			IP:      ip4,
			Subnet:  mask,
			Gateway: ai.gw4,
		})
	}

	// Mark conflicted if multiple phones have the same IP or same subnet gateway
	for i := range tethers {
		if tethers[i].IP != "" && ipCount[tethers[i].IP] > 1 {
			tethers[i].Conflicted = true
		}
	}

	return tethers, nil
}

// DeconflictTethers automatically detects IP / subnet conflicts among multiple USB phones
// and assigns unique, collision-free IPs in the same subnet with strong host isolation.
func DeconflictTethers() ([]string, error) {
	tetherMu.Lock()
	defer tetherMu.Unlock()

	tethers, err := DetectTethers()
	if err != nil {
		return nil, err
	}

	if len(tethers) <= 1 {
		return nil, nil // No conflicts possible with 0 or 1 phone
	}

	var actions []string
	usedIPs := make(map[string]bool)
	usedGateways := make(map[string]string) // gw -> adapterName

	for _, t := range tethers {
		if t.IP == "" {
			continue
		}

		gw := t.Gateway
		if gw == "" {
			// Infer default Android gateway if unknown (e.g. 192.168.42.1 or 192.168.43.1)
			parts := strings.Split(t.IP, ".")
			if len(parts) == 4 {
				gw = fmt.Sprintf("%s.%s.%s.1", parts[0], parts[1], parts[2])
			}
		}

		needsNewIP := false
		if usedIPs[t.IP] {
			needsNewIP = true
		}
		if origAdapter, ok := usedGateways[gw]; ok && origAdapter != t.Name {
			// Another phone already has this exact gateway in the same subnet
			needsNewIP = true
		}

		if !needsNewIP {
			usedIPs[t.IP] = true
			usedGateways[gw] = t.Name
			continue
		}

		// Find a free IP in the same /24 subnet (starting at .130)
		parts := strings.Split(t.IP, ".")
		if len(parts) != 4 {
			continue
		}
		base := fmt.Sprintf("%s.%s.%s", parts[0], parts[1], parts[2])
		var newIP string
		for host := 130; host <= 240; host++ {
			candidate := fmt.Sprintf("%s.%d", base, host)
			if !usedIPs[candidate] {
				newIP = candidate
				break
			}
		}
		if newIP == "" {
			continue
		}

		usedIPs[newIP] = true
		usedGateways[gw] = t.Name

		// Reconfigure Windows IP for this tether adapter
		mask := t.Subnet
		if mask == "" {
			mask = "255.255.255.0"
		}

		// Configure static IP, Gateway and DNS via netsh
		setIPCmd := exec.Command("netsh", "interface", "ipv4", "set", "address",
			"name="+t.Name, "source=static", "address="+newIP, "mask="+mask, "gateway="+gw, "store=active")
		setIPCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if out, err := setIPCmd.CombinedOutput(); err != nil {
			logx.Printf("warning: could not deconflict %s: %v (%s)\n", t.Name, err, strings.TrimSpace(string(out)))
			continue
		}

		// Configure DNS to 1.1.1.1 to prevent DNS lock
		setDNSCmd := exec.Command("netsh", "interface", "ipv4", "set", "dns",
			"name="+t.Name, "source=static", "address=1.1.1.1", "store=active")
		setDNSCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		setDNSCmd.Run()

		// Configure Strong Host Model (disable weak host send/receive)
		strongCmd := exec.Command("netsh", "interface", "ipv4", "set", "interface",
			"interface="+strconv.Itoa(t.Index), "weakhostsend=disabled", "weakhostreceive=disabled", "store=active")
		strongCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		strongCmd.Run()

		tetherRestore = append(tetherRestore, t.Name)
		msg := fmt.Sprintf("📱 Phone Tether [%s - %s]: Resolved IP conflict %s -> %s (Gateway: %s)",
			t.Name, t.Desc, t.IP, newIP, gw)
		logx.Printf("%s\n", msg)
		actions = append(actions, msg)
	}

	if len(tetherRestore) > 0 {
		os.WriteFile(tetherStateDir, []byte(strings.Join(tetherRestore, "\n")), 0o600)
	}

	return actions, nil
}

// RestoreTethers reverts any modified USB tether adapters back to DHCP.
func RestoreTethers() {
	tetherMu.Lock()
	defer tetherMu.Unlock()

	var toRestore []string
	if len(tetherRestore) > 0 {
		toRestore = tetherRestore
	} else if data, err := os.ReadFile(tetherStateDir); err == nil {
		toRestore = strings.Split(strings.TrimSpace(string(data)), "\n")
	}

	for _, name := range toRestore {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		// Reset address and DNS back to DHCP
		c1 := exec.Command("netsh", "interface", "ipv4", "set", "address", "name="+name, "source=dhcp")
		c1.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		c1.Run()

		c2 := exec.Command("netsh", "interface", "ipv4", "set", "dns", "name="+name, "source=dhcp")
		c2.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		c2.Run()
	}

	tetherRestore = nil
	os.Remove(tetherStateDir)
}
