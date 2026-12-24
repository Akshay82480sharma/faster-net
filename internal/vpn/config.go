package vpn

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Proxy types a config can name. Not all of them can be connected with: see Unsupported.
const (
	TypeSocks5     = "socks5"
	TypeSocks5TLS  = "socks5s"
	TypeHTTP       = "http"
	TypeHTTPS      = "https"
	TypeShadowsock = "shadowsocks"
	TypeWireGuard  = "wireguard"
)

// WireGuardConfig holds parsed WireGuard tunnel parameters.
type WireGuardConfig struct {
	PrivateKey   string   `json:"private_key"`
	Address      string   `json:"address"`
	DNS          string   `json:"dns"`
	MTU          int      `json:"mtu"`
	PublicKey    string   `json:"public_key"`
	PresharedKey string   `json:"preshared_key"`
	Endpoint     string   `json:"endpoint"`
	AllowedIPs   []string `json:"allowed_ips"`
}

// Config defines the configuration for the proxy.
type Config struct {
	Enabled            bool             `json:"enabled"`
	Type               string           `json:"type"`   // socks5, socks5s, http, https, wireguard, shadowsocks
	Server             string           `json:"server"` // host:port
	Username           string           `json:"username,omitempty"`
	Password           string           `json:"password,omitempty"`
	Cipher             string           `json:"cipher,omitempty"` // for shadowsocks
	TLS                bool             `json:"tls,omitempty"`    // true for socks5s and https
	InsecureSkipVerify bool             `json:"insecure_skip_verify,omitempty"`
	Killswitch         bool             `json:"killswitch"`      // block non-VPN traffic when VPN is active
	DNS                string           `json:"dns,omitempty"`   // secure DNS server over VPN (e.g. 1.1.1.1:53)
	IPv6Protection     bool             `json:"ipv6_protection"` // block IPv6 leaks if VPN is IPv4-only
	WireGuard          *WireGuardConfig `json:"wireguard,omitempty"`
}

// DefaultConfig returns safe defaults.
func DefaultConfig() Config {
	return Config{
		Enabled:        false,
		Type:           TypeSocks5,
		Killswitch:     true,
		DNS:            "1.1.1.1:53",
		IPv6Protection: true,
	}
}

// ParseURL parses a VPN proxy or WireGuard URL into a Config.
// Supported schemes: socks5://, socks5s://, http://, https://, ss://, wg://, wireguard://
func ParseURL(raw string) (*Config, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("empty VPN URL")
	}

	cfg := DefaultConfig()
	cfg.Enabled = true

	// Handle wg:// or wireguard:// pointing to a .conf file
	if strings.HasPrefix(raw, "wg://") || strings.HasPrefix(raw, "wireguard://") {
		path := raw[strings.Index(raw, "://")+3:]
		path = strings.TrimPrefix(path, "/")
		if path != "" && (strings.HasSuffix(path, ".conf") || fileExists(path)) {
			return ParseWireGuardFile(path)
		}
		cfg.Type = TypeWireGuard
		cfg.Server = path
		return &cfg, nil
	}

	// If raw string has no scheme but ends in .conf or .json, try file parsing
	if !strings.Contains(raw, "://") {
		if strings.HasSuffix(raw, ".conf") {
			return ParseWireGuardFile(raw)
		}
		if strings.HasSuffix(raw, ".json") {
			return LoadConfigFile(raw)
		}
		// Default to socks5:// if no scheme provided
		raw = "socks5://" + raw
	}

	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid VPN URL %q: %w", raw, err)
	}

	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "socks5":
		cfg.Type = TypeSocks5
	case "socks5s", "socks5+tls":
		cfg.Type = TypeSocks5TLS
		cfg.TLS = true
	case "http":
		cfg.Type = TypeHTTP
	case "https":
		cfg.Type = TypeHTTPS
		cfg.TLS = true
	case "ss", "shadowsocks":
		cfg.Type = TypeShadowsock
	default:
		return nil, fmt.Errorf("unsupported VPN scheme %q (supported: socks5, socks5s, http, https, ss, wg)", scheme)
	}

	host := u.Hostname()
	port := u.Port()
	if port == "" {
		switch cfg.Type {
		case TypeSocks5, TypeSocks5TLS:
			port = "1080"
		case TypeHTTP:
			port = "8080"
		case TypeHTTPS:
			port = "8443"
		case TypeShadowsock:
			port = "8388"
		case TypeWireGuard:
			port = "51820"
		default:
			port = "1080"
		}
	}
	cfg.Server = net.JoinHostPort(host, port)

	if u.User != nil {
		cfg.Username = u.User.Username()
		cfg.Password, _ = u.User.Password()
	}

	// Parse query params for extra options
	q := u.Query()
	if ks := q.Get("killswitch"); ks != "" {
		cfg.Killswitch = parseBool(ks, true)
	}
	if dns := q.Get("dns"); dns != "" {
		cfg.DNS = dns
	}
	if insec := q.Get("insecure"); insec != "" {
		cfg.InsecureSkipVerify = parseBool(insec, false)
	}
	if v6 := q.Get("ipv6_protection"); v6 != "" {
		cfg.IPv6Protection = parseBool(v6, true)
	}

	return &cfg, nil
}

// Unsupported returns an error for the types FasterNet can read but not connect with. Without this they
// would look switched on while every connection fails.
func (c *Config) Unsupported() error {
	switch c.Type {
	case TypeWireGuard, TypeShadowsock:
		return fmt.Errorf("FasterNet can't connect with %s yet: use a SOCKS5 or HTTPS proxy, or -warp with the Cloudflare WARP app", c.Type)
	}
	return nil
}

// LoadConfigFile parses a JSON or WireGuard config file.
func LoadConfigFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading VPN config %q: %w", path, err)
	}

	// If extension is .conf or content has INI section [Interface], treat as WireGuard
	if strings.HasSuffix(strings.ToLower(path), ".conf") || strings.Contains(string(data), "[Interface]") {
		return parseWireGuardData(string(data))
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing JSON VPN config %q: %w", path, err)
	}
	if cfg.Server == "" && (cfg.WireGuard == nil || cfg.WireGuard.Endpoint == "") {
		return nil, errors.New("VPN config missing server/endpoint")
	}
	if cfg.DNS == "" {
		cfg.DNS = "1.1.1.1:53"
	}
	return &cfg, nil
}

// ParseWireGuardFile loads and parses a standard WireGuard .conf file.
func ParseWireGuardFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading WireGuard config %q: %w", path, err)
	}
	cfg, err := parseWireGuardData(string(data))
	if err != nil {
		return nil, fmt.Errorf("parsing %q: %w", path, err)
	}
	return cfg, nil
}

// ParseWireGuard reads the text of a WireGuard .conf file.
func ParseWireGuard(content string) (*WireGuardConfig, error) {
	c, err := parseWireGuardData(content)
	if err != nil {
		return nil, err
	}
	return c.WireGuard, nil
}

func parseWireGuardData(content string) (*Config, error) {
	wg := &WireGuardConfig{}
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.Type = TypeWireGuard
	cfg.WireGuard = wg

	scanner := bufio.NewScanner(strings.NewReader(content))
	currentSection := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			currentSection = strings.ToLower(line[1 : len(line)-1])
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.TrimSpace(parts[1])

		switch currentSection {
		case "interface":
			switch key {
			case "privatekey":
				wg.PrivateKey = val
			case "address":
				wg.Address = val
			case "dns":
				wg.DNS = val
				cfg.DNS = val
			case "mtu":
				if m, err := strconv.Atoi(val); err == nil {
					wg.MTU = m
				}
			}
		case "peer":
			switch key {
			case "publickey":
				wg.PublicKey = val
			case "presharedkey":
				wg.PresharedKey = val
			case "endpoint":
				wg.Endpoint = val
				cfg.Server = val
			case "allowedips":
				ips := strings.Split(val, ",")
				for _, ip := range ips {
					if t := strings.TrimSpace(ip); t != "" {
						wg.AllowedIPs = append(wg.AllowedIPs, t)
					}
				}
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if wg.Endpoint == "" {
		return nil, errors.New("WireGuard config missing Peer Endpoint")
	}
	return &cfg, nil
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func parseBool(s string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

// FindDefaultConfigFile looks for faster-net-vpn.conf or faster-net-vpn.json
func FindDefaultConfigFile(dirs ...string) string {
	candidates := []string{"faster-net-vpn.conf", "faster-net-vpn.json", "vpn.conf", "vpn.json"}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		for _, name := range candidates {
			p := filepath.Join(dir, name)
			if fileExists(p) {
				return p
			}
		}
	}
	return ""
}
