package vpn

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"faster-net/internal/engine"
)

func TestParseURL(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		wantType   string
		wantServer string
		wantUser   string
		wantPass   string
		wantTLS    bool
	}{
		{
			name:       "simple socks5",
			raw:        "socks5://1.2.3.4:1080",
			wantType:   TypeSocks5,
			wantServer: "1.2.3.4:1080",
		},
		{
			name:       "socks5 with auth and params",
			raw:        "socks5://alice:secret@vpn.example.com:1080?killswitch=true&dns=1.1.1.1:53",
			wantType:   TypeSocks5,
			wantServer: "vpn.example.com:1080",
			wantUser:   "alice",
			wantPass:   "secret",
		},
		{
			name:       "socks5 over tls",
			raw:        "socks5s://sec.example.com:1080",
			wantType:   TypeSocks5TLS,
			wantServer: "sec.example.com:1080",
			wantTLS:    true,
		},
		{
			name:       "http connect",
			raw:        "http://proxy.corp.net:8080",
			wantType:   TypeHTTP,
			wantServer: "proxy.corp.net:8080",
		},
		{
			name:       "https connect",
			raw:        "https://admin:pass@proxy.secure.net:8443",
			wantType:   TypeHTTPS,
			wantServer: "proxy.secure.net:8443",
			wantUser:   "admin",
			wantPass:   "pass",
			wantTLS:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := ParseURL(tt.raw)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.Type != tt.wantType {
				t.Errorf("Type = %q, want %q", cfg.Type, tt.wantType)
			}
			if cfg.Server != tt.wantServer {
				t.Errorf("Server = %q, want %q", cfg.Server, tt.wantServer)
			}
			if cfg.Username != tt.wantUser {
				t.Errorf("Username = %q, want %q", cfg.Username, tt.wantUser)
			}
			if cfg.Password != tt.wantPass {
				t.Errorf("Password = %q, want %q", cfg.Password, tt.wantPass)
			}
			if cfg.TLS != tt.wantTLS {
				t.Errorf("TLS = %v, want %v", cfg.TLS, tt.wantTLS)
			}
			if !cfg.Enabled {
				t.Errorf("Enabled = false, want true")
			}
		})
	}
}

func TestWireGuardConfigParsing(t *testing.T) {
	confContent := `
[Interface]
PrivateKey = aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa=
Address = 10.13.13.2/32
DNS = 1.1.1.1
MTU = 1420

[Peer]
PublicKey = bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb=
Endpoint = 198.51.100.50:51820
AllowedIPs = 0.0.0.0/0, ::/0
`
	tmp := filepath.Join(t.TempDir(), "wg0.conf")
	if err := os.WriteFile(tmp, []byte(confContent), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := ParseWireGuardFile(tmp)
	if err != nil {
		t.Fatalf("failed to parse wireguard conf: %v", err)
	}

	if cfg.Type != TypeWireGuard {
		t.Errorf("Type = %q, want %q", cfg.Type, TypeWireGuard)
	}
	if cfg.Server != "198.51.100.50:51820" {
		t.Errorf("Server = %q, want %q", cfg.Server, "198.51.100.50:51820")
	}
	if cfg.DNS != "1.1.1.1" {
		t.Errorf("DNS = %q, want %q", cfg.DNS, "1.1.1.1")
	}
	if cfg.WireGuard == nil || cfg.WireGuard.Address != "10.13.13.2/32" {
		t.Errorf("WireGuard.Address = %v, want 10.13.13.2/32", cfg.WireGuard)
	}
}

func TestManagerStatusAndToggle(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Server = "vpn.example.com:1080"
	cfg.Enabled = false

	mgr := NewManager(&cfg)
	if mgr.IsActive() {
		t.Error("expected inactive initially")
	}

	mgr.SetActive(true)
	if !mgr.IsActive() {
		t.Error("expected active after SetActive(true)")
	}

	summary := mgr.StatusSummary()
	if summary == "" || summary == "Disabled" {
		t.Errorf("expected active summary, got %q", summary)
	}

	mgr.SetActive(false)
	if mgr.IsActive() {
		t.Error("expected inactive after SetActive(false)")
	}
}

// TestSocks5AndHTTPHandshake runs an in-process dummy SOCKS5 and HTTP proxy to test tunnel handshakes.
func TestSocks5TunnelHandshake(t *testing.T) {
	// Start a dummy SOCKS5 server on loopback
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		// Read method negotiation
		var buf [256]byte
		n, _ := conn.Read(buf[:])
		if n < 3 || buf[0] != 0x05 {
			return
		}
		// Reply NO AUTH
		conn.Write([]byte{0x05, 0x00})

		// Read CONNECT
		n, _ = conn.Read(buf[:])
		if n < 7 || buf[0] != 0x05 || buf[1] != 0x01 {
			return
		}
		// Reply SUCCESS
		conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0x1f, 0x90})

		// Echo loop
		ioCopy := func() {
			for {
				n, err := conn.Read(buf[:])
				if err != nil || n == 0 {
					return
				}
				conn.Write(buf[:n])
			}
		}
		ioCopy()
	}()

	cfg := &Config{
		Enabled:    true,
		Type:       TypeSocks5,
		Server:     ln.Addr().String(),
		Killswitch: true,
	}
	mgr := NewManager(cfg)

	// Create dummy slot
	sl := &engine.Slot{
		Name: "test-adapter"}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	conn, err := mgr.DialTCP(ctx, sl, engine.Fam4, "example.com", 80)
	if err != nil {
		t.Fatalf("DialTCP failed: %v", err)
	}
	defer conn.Close()

	// Write ping, expect ping back
	msg := []byte("hello-vpn")
	if _, err := conn.Write(msg); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	reply := make([]byte, len(msg))
	if _, err := conn.Read(reply); err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if string(reply) != string(msg) {
		t.Errorf("got %q, want %q", reply, msg)
	}
}

func TestHTTPTunnelHandshake(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		var buf [1024]byte
		n, _ := conn.Read(buf[:])
		req := string(buf[:n])
		if !strings.Contains(req, "CONNECT ") {
			return
		}
		// HTTP 200 Connection established
		conn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

		// Echo loop
		for {
			n, err := conn.Read(buf[:])
			if err != nil || n == 0 {
				return
			}
			conn.Write(buf[:n])
		}
	}()

	cfg := &Config{
		Enabled:    true,
		Type:       TypeHTTP,
		Server:     ln.Addr().String(),
		Killswitch: true,
	}
	mgr := NewManager(cfg)
	sl := &engine.Slot{Name: "test-adapter"}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	conn, err := mgr.DialTCP(ctx, sl, engine.Fam4, "secure.site.com", 443)
	if err != nil {
		t.Fatalf("DialTCP HTTP CONNECT failed: %v", err)
	}
	defer conn.Close()

	msg := []byte("test-payload-through-http-vpn")
	if _, err := conn.Write(msg); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	reply := make([]byte, len(msg))
	if _, err := conn.Read(reply); err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if string(reply) != string(msg) {
		t.Errorf("got %q, want %q", reply, msg)
	}
}

func TestSecureDNSPacketConn(t *testing.T) {
	// Mock a DNS-over-TCP server
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				// Read SOCKS5 method handshake
				var b [256]byte
				c.Read(b[:])
				c.Write([]byte{0x05, 0x00}) // NO AUTH
				c.Read(b[:])                // CONNECT
				c.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 53})

				// Now DNS over TCP: 2-byte len + query
				var lenBuf [2]byte
				c.Read(lenBuf[:])
				qLen := int(lenBuf[0])<<8 | int(lenBuf[1])
				q := make([]byte, qLen)
				c.Read(q)

				// Echo back as response with length prefix
				resp := append([]byte{byte(qLen >> 8), byte(qLen)}, q...)
				c.Write(resp)
			}(conn)
		}
	}()

	cfg := &Config{
		Enabled:    true,
		Type:       TypeSocks5,
		Server:     ln.Addr().String(),
		DNS:        "1.1.1.1:53",
		Killswitch: true,
	}
	mgr := NewManager(cfg)
	sl := &engine.Slot{Name: "test-adapter"}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	dnsAddr, _ := net.ResolveUDPAddr("udp", "127.0.0.1:53")
	pc, err := mgr.ListenUDP(ctx, sl, engine.Fam4, dnsAddr)
	if err != nil {
		t.Fatalf("ListenUDP failed: %v", err)
	}
	defer pc.Close()

	dnsQuery := []byte{0x12, 0x34, 0x01, 0x00, 0x00, 0x01} // Dummy DNS query
	if _, err := pc.WriteTo(dnsQuery, dnsAddr); err != nil {
		t.Fatalf("WriteTo failed: %v", err)
	}

	pc.SetReadDeadline(time.Now().Add(2 * time.Second))
	respBuf := make([]byte, 512)
	n, from, err := pc.ReadFrom(respBuf)
	if err != nil {
		t.Fatalf("ReadFrom failed: %v", err)
	}
	if n != len(dnsQuery) {
		t.Fatalf("got %d bytes, want %d", n, len(dnsQuery))
	}
	if from.String() != dnsAddr.String() {
		t.Errorf("from = %v, want %v", from, dnsAddr)
	}
}
