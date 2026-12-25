package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type SpeedifyConfig struct {
	Version       int               `json:"version"`
	Priorities    map[string]string `json:"priorities"` // adapter -> "always", "secondary", "backup", "never"
	OverflowMbps  float64           `json:"overflow_mbps"`
	Mode          string            `json:"mode"` // "speed", "aggregate", "streaming", "redundant"
	BypassDomains []string          `json:"bypass_domains"`
	BypassIPs     []string          `json:"bypass_ips"`
	BypassPorts   []int             `json:"bypass_ports"`
	GameTunnel    bool              `json:"game_tunnel,omitempty"` // blocked games may use the tunnel in GameTunnelPath
}

// DefaultMode is used until a mode is chosen. Links are rarely equally fast, and then sharing connections
// out evenly leaves the fast one waiting for the slow one.
const DefaultMode = "speed"

func SpeedifyConfigPath(dir string) string {
	return filepath.Join(limitsDir(dir), "speedify.json")
}

// LoadSpeedifyConfig reads the persistent Speedify settings.
func LoadSpeedifyConfig(dir string) (*SpeedifyConfig, error) {
	b, err := os.ReadFile(SpeedifyConfigPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return &SpeedifyConfig{
			Version:    1,
			Priorities: make(map[string]string),
			Mode:       DefaultMode,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg SpeedifyConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", SpeedifyConfigPath(dir), err)
	}
	if cfg.Priorities == nil {
		cfg.Priorities = make(map[string]string)
	}
	if cfg.Mode == "" {
		cfg.Mode = DefaultMode
	}
	return &cfg, nil
}

// SaveSpeedifyConfig atomically persists Speedify settings.
func SaveSpeedifyConfig(dir string, cfg *SpeedifyConfig) error {
	if cfg == nil {
		return nil
	}
	if err := os.MkdirAll(limitsDir(dir), 0o755); err != nil {
		return err
	}
	cfg.Version = 1
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := SpeedifyConfigPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, SpeedifyConfigPath(dir))
}

// AddBypass adds a site, an address (range) or a port to what goes around FasterNet.
func (c *SpeedifyConfig) AddBypass(target string) error {
	target = strings.ToLower(strings.TrimSpace(target))
	if port, err := strconv.Atoi(target); err == nil {
		if port < 1 || port > 65535 {
			return fmt.Errorf("a port is a number from 1 to 65535")
		}
		if !slices.Contains(c.BypassPorts, port) {
			c.BypassPorts = append(c.BypassPorts, port)
		}
		return nil
	}
	_, addrErr := netip.ParseAddr(target)
	_, rangeErr := netip.ParsePrefix(target)
	list := &c.BypassDomains
	if addrErr == nil || rangeErr == nil {
		list = &c.BypassIPs
	} else if name := strings.TrimPrefix(target, "*."); !strings.Contains(name, ".") || strings.ContainsAny(name, " /:@?#*") {
		return fmt.Errorf("%q is not a site, an address or a port", target)
	}
	if !slices.Contains(*list, target) {
		*list = append(*list, target)
	}
	return nil
}

// RemoveBypass takes out what AddBypass added.
func (c *SpeedifyConfig) RemoveBypass(target string) {
	target = strings.TrimSpace(target)
	same := func(s string) bool { return strings.EqualFold(s, target) }
	c.BypassDomains = slices.DeleteFunc(c.BypassDomains, same)
	c.BypassIPs = slices.DeleteFunc(c.BypassIPs, same)
	c.BypassPorts = slices.DeleteFunc(c.BypassPorts, func(p int) bool { return strconv.Itoa(p) == target })
}
