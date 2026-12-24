package tun

import (
	"bytes"
	"errors"

	"golang.org/x/sys/windows/registry"

	"faster-net/internal/logx"
)

// Windows keeps which connection its Mobile Hotspot shares in the registry. While FasterNet is on that is
// our adapter, so the hotspot's devices get the merged connection. What was there before is kept next to
// it and put back, as the setting would otherwise name an adapter that is gone.
const (
	sharingKey    = `SYSTEM\CurrentControlSet\Services\icssvc\Settings`
	sharingValue  = "PreferredPublicInterface"
	sharingBefore = "PreferredPublicInterfaceBeforeFasterNet"
)

// ourGUID is the adapter's fixed GUID (see init in tun_windows.go) in the registry's byte order.
var ourGUID = []byte{0x7e, 0x5a, 0x0d, 0x3f, 0x1c, 0x9b, 0x52, 0x4e, 0x8a, 0x47, 0x1c, 0x6b, 0x2d, 0x9e, 0x5f, 0x30}

// shareOurs makes the hotspot share FasterNet's adapter.
func shareOurs(root registry.Key, path string) error {
	k, _, err := registry.CreateKey(root, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if old, _, err := k.GetBinaryValue(sharingValue); err == nil && len(old) > 0 && !bytes.Equal(old, ourGUID) {
		if err := k.SetBinaryValue(sharingBefore, old); err != nil {
			return err
		}
	}
	return k.SetBinaryValue(sharingValue, ourGUID)
}

// shareAsBefore undoes shareOurs. A choice made since then stays.
func shareAsBefore(root registry.Key, path string) error {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	old, _, oldErr := k.GetBinaryValue(sharingBefore)
	if now, _, err := k.GetBinaryValue(sharingValue); err == nil && bytes.Equal(now, ourGUID) {
		if oldErr == nil {
			err = k.SetBinaryValue(sharingValue, old)
		} else {
			err = k.DeleteValue(sharingValue)
		}
		if err != nil {
			return err
		}
	}
	if oldErr == nil {
		return k.DeleteValue(sharingBefore)
	}
	return nil
}

func releaseSharing() {
	if err := shareAsBefore(registry.LOCAL_MACHINE, sharingKey); err != nil {
		logx.Printf("warning: the hotspot's shared connection was not put back: %v\n", err)
	}
}
