package engine

import (
	"net"
	"strconv"
	"strings"
	"sync"
)

// BypassRuleManager provides Speedify-compatible streaming and domain bypass.
// Flows matching bypass rules avoid VPN tunnels or multi-WAN bonding encapsulation
// and route cleanly through the default physical network interface.
type BypassRuleManager struct {
	mu      sync.RWMutex
	domains map[string]struct{}
	ipNets  []*net.IPNet
	ports   map[int]struct{}
	enabled bool
}

// NewBypassRuleManager initializes bypass manager with sensible defaults for local LAN and streaming.
func NewBypassRuleManager() *BypassRuleManager {
	bm := &BypassRuleManager{
		domains: make(map[string]struct{}),
		ports:   make(map[int]struct{}),
		enabled: true,
	}

	// Add default private LAN subnets (RFC 1918)
	defaultCIDRs := []string{
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"169.254.0.0/16",
		"fe80::/10",
	}
	for _, cidr := range defaultCIDRs {
		_, ipNet, err := net.ParseCIDR(cidr)
		if err == nil {
			bm.ipNets = append(bm.ipNets, ipNet)
		}
	}

	// Add popular streaming service domains (Speedify Streaming Bypass defaults)
	defaultDomains := []string{
		"netflix.com",
		"nflxext.com",
		"nflximg.net",
		"nflxvideo.net",
		"disneyplus.com",
		"disney-portal.my.onetrust",
		"bamgrid.com",
		"primevideo.com",
		"amazonvideo.com",
		"hotstar.com",
		"hulu.com",
		"hbomax.com",
		"max.com",
	}
	for _, d := range defaultDomains {
		bm.domains[strings.ToLower(d)] = struct{}{}
	}

	return bm
}

// Replace puts a new set of user rules on top of the defaults, e.g. after the settings changed.
// Addresses that can't be read are left out.
func (bm *BypassRuleManager) Replace(domains, ips []string, ports []int) {
	fresh := NewBypassRuleManager()
	for _, d := range domains {
		fresh.AddDomain(d)
	}
	for _, ip := range ips {
		_ = fresh.AddIP(ip)
	}
	for _, p := range ports {
		fresh.AddPort(p)
	}
	bm.mu.Lock()
	bm.domains, bm.ipNets, bm.ports = fresh.domains, fresh.ipNets, fresh.ports
	bm.mu.Unlock()
}

// SetEnabled turns bypass rule evaluation on or off.
func (bm *BypassRuleManager) SetEnabled(enabled bool) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.enabled = enabled
}

// IsEnabled reports whether bypass is currently active.
func (bm *BypassRuleManager) IsEnabled() bool {
	bm.mu.RLock()
	defer bm.mu.RUnlock()
	return bm.enabled
}

// AddDomain adds a domain or domain suffix to the bypass list.
func (bm *BypassRuleManager) AddDomain(domain string) {
	d := strings.ToLower(strings.TrimSpace(domain))
	d = strings.TrimPrefix(d, "*.")
	if d == "" {
		return
	}
	bm.mu.Lock()
	bm.domains[d] = struct{}{}
	bm.mu.Unlock()
}

// RemoveDomain removes a domain from the bypass list.
func (bm *BypassRuleManager) RemoveDomain(domain string) {
	d := strings.ToLower(strings.TrimSpace(domain))
	d = strings.TrimPrefix(d, "*.")
	bm.mu.Lock()
	delete(bm.domains, d)
	bm.mu.Unlock()
}

// Domains returns all currently configured bypass domains.
func (bm *BypassRuleManager) Domains() []string {
	bm.mu.RLock()
	defer bm.mu.RUnlock()
	list := make([]string, 0, len(bm.domains))
	for d := range bm.domains {
		list = append(list, d)
	}
	return list
}

// AddIP adds an IP or CIDR block to bypass.
func (bm *BypassRuleManager) AddIP(cidrOrIP string) error {
	s := strings.TrimSpace(cidrOrIP)
	if !strings.Contains(s, "/") {
		if strings.Contains(s, ":") {
			s += "/128"
		} else {
			s += "/32"
		}
	}
	_, ipNet, err := net.ParseCIDR(s)
	if err != nil {
		return err
	}
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.ipNets = append(bm.ipNets, ipNet)
	return nil
}

// AddPort adds a port to bypass.
func (bm *BypassRuleManager) AddPort(port int) {
	if port <= 0 || port > 65535 {
		return
	}
	bm.mu.Lock()
	bm.ports[port] = struct{}{}
	bm.mu.Unlock()
}

// RemovePort removes a port from bypass.
func (bm *BypassRuleManager) RemovePort(port int) {
	bm.mu.Lock()
	delete(bm.ports, port)
	bm.mu.Unlock()
}

// Ports returns all bypassed ports.
func (bm *BypassRuleManager) Ports() []int {
	bm.mu.RLock()
	defer bm.mu.RUnlock()
	list := make([]int, 0, len(bm.ports))
	for p := range bm.ports {
		list = append(list, p)
	}
	return list
}

// Matches returns true if destination host or port matches any bypass rule.
func (bm *BypassRuleManager) Matches(host string, port int) bool {
	bm.mu.RLock()
	defer bm.mu.RUnlock()

	if !bm.enabled {
		return false
	}

	// 1. Check Port Bypass
	if _, ok := bm.ports[port]; ok {
		return true
	}

	h := strings.ToLower(strings.TrimSpace(host))
	// Strip port if host was formatted as host:port
	if sh, sp, err := net.SplitHostPort(h); err == nil {
		h = sh
		if p, err := strconv.Atoi(sp); err == nil && port == 0 {
			if _, ok := bm.ports[p]; ok {
				return true
			}
		}
	}

	// 2. Check IP / CIDR Bypass
	if ip := net.ParseIP(h); ip != nil {
		for _, ipNet := range bm.ipNets {
			if ipNet.Contains(ip) {
				return true
			}
		}
		return false
	}

	// 3. Check Domain / Suffix Bypass
	if _, ok := bm.domains[h]; ok {
		return true
	}
	// Check subdomains: e.g. "api.netflix.com" matches "netflix.com"
	for d := range bm.domains {
		if strings.HasSuffix(h, "."+d) {
			return true
		}
	}

	return false
}
