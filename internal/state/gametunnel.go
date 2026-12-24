package state

import (
	"os"
	"path/filepath"
)

// GameTunnelPath is the WireGuard file for games that a network blocks. It holds a private key, so only
// the user may read it.
func GameTunnelPath(dir string) string { return filepath.Join(limitsDir(dir), "game-tunnel.conf") }

// SaveGameTunnel stores that file.
func SaveGameTunnel(dir string, conf []byte) error {
	if err := os.MkdirAll(limitsDir(dir), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(limitsDir(dir), "game-tunnel-*.tmp") // made with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(conf)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return ReplaceFile(tmp.Name(), GameTunnelPath(dir))
}
