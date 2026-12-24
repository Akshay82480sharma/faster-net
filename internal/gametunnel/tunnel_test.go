package gametunnel

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"

	"faster-net/internal/engine"
	"faster-net/internal/nics"
)

func keys(t *testing.T) (private, public []byte) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k.Bytes(), k.PublicKey().Bytes()
}

func conf(private, public []byte, endpoint string) string {
	b64 := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = fd00::2/128, 10.9.0.2/32\nMTU = 1280\n[Peer]\nPublicKey = %s\nAllowedIPs = 0.0.0.0/0\nEndpoint = %s\n", b64(private), b64(public), endpoint)
}

func slot(t *testing.T) *engine.Slot {
	t.Helper()
	s := engine.NewScheduler([]nics.Nic{{Name: "lo", IP: net.IPv4(127, 0, 0, 1), Weight: 1}})
	return s.AcquireNormal(engine.Fam4, nil)
}

// A real WireGuard server, with an echo service on 10.9.0.1 inside it.
func TestTunnelCarriesTCPAndUDP(t *testing.T) {
	serverKey, serverPub := keys(t)
	clientKey, clientPub := keys(t)
	inside := netip.MustParseAddr("10.9.0.1")
	tun, stack, err := netstack.CreateNetTUN([]netip.Addr{inside}, nil, 1280)
	if err != nil {
		t.Fatal(err)
	}
	server := device.NewDevice(tun, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	defer server.Close()
	if err := server.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=0\npublic_key=%s\nallowed_ip=10.9.0.2/32\n", hex.EncodeToString(serverKey), hex.EncodeToString(clientPub))); err != nil {
		t.Fatal(err)
	}
	if err := server.Up(); err != nil {
		t.Fatal(err)
	}
	info, _ := server.IpcGet()
	_, port, _ := strings.Cut(info, "listen_port=")
	port, _, _ = strings.Cut(port, "\n")
	ln, err := stack.ListenTCPAddrPort(netip.AddrPortFrom(inside, 443))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	pc, err := stack.ListenUDPAddrPort(netip.AddrPortFrom(inside, 7500))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		buf := make([]byte, 2000)
		for {
			n, a, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			pc.WriteTo(buf[:n], a)
		}
	}()

	tunnel, err := Parse(conf(clientKey, serverPub, "127.0.0.1:"+port))
	if err != nil {
		t.Fatal(err)
	}
	defer tunnel.Close()
	if s := tunnel.State(); s != "waiting" {
		t.Errorf("state %q before its first use", s)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sl := slot(t)
	c, err := tunnel.DialTCP(ctx, sl, "10.9.0.1", 443)
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("hello"))
	buf := make([]byte, 5)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("TCP: %q, %v", buf, err)
	}
	c.Close()
	u, err := tunnel.ListenUDP(ctx, sl)
	if err != nil {
		t.Fatal(err)
	}
	u.WriteTo([]byte("match"), &net.UDPAddr{IP: net.IPv4(10, 9, 0, 1), Port: 7500})
	u.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, _, err := u.ReadFrom(buf); err != nil || string(buf[:n]) != "match" {
		t.Fatalf("UDP: %q, %v", buf[:n], err)
	}
	if s := tunnel.State(); s != "working" {
		t.Errorf("state %q after it worked", s)
	}
	tunnel.Close()
	if _, err := tunnel.DialTCP(ctx, sl, "10.9.0.1", 443); err == nil {
		t.Error("a closed tunnel still connects")
	}
}

func TestTunnelReportsNoAnswer(t *testing.T) {
	private, public := keys(t)
	silent, _ := net.ListenPacket("udp4", "127.0.0.1:0")
	defer silent.Close()
	tunnel, err := Parse(conf(private, public, silent.LocalAddr().String()))
	if err != nil {
		t.Fatal(err)
	}
	defer tunnel.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := tunnel.DialTCP(ctx, slot(t), "10.9.0.1", 443); err == nil || tunnel.State() != "failing" {
		t.Fatalf("err %v, state %s", err, tunnel.State())
	}
}

func TestParseRefusesBadFiles(t *testing.T) {
	private, public := keys(t)
	good := conf(private, public, "engage.cloudflareclient.com:2408")
	tunnel, err := Parse(good)
	if err != nil {
		t.Fatal(err)
	}
	if len(tunnel.ports) != 4 || tunnel.ports[0] != 2408 || tunnel.local.String() != "10.9.0.2" {
		t.Errorf("ports %v, address %v", tunnel.ports, tunnel.local)
	}
	secret := base64.StdEncoding.EncodeToString(private)
	for name, bad := range map[string]string{
		"empty": "", "no key": strings.Replace(good, "PrivateKey = "+secret, "", 1), "short key": strings.Replace(good, secret, secret[:20], 1),
		"no server": strings.Replace(good, "Endpoint", "X", 1), "no port": strings.Replace(good, ":2408", "", 1),
		"only IPv6": strings.Replace(good, ", 10.9.0.2/32", "", 1), "line break in the key": strings.Replace(good, secret, "a\nendpoint=evil", 1),
	} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%s was accepted", name)
		} else if strings.Contains(err.Error(), secret[:20]) {
			t.Errorf("%s: the error shows the key", name)
		}
	}
}
