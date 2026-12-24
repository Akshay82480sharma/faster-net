package tun

import (
	"bytes"
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestHotspotSettingIsPutBack(t *testing.T) {
	g, err := windows.GUIDFromString("{3f0d5a7e-9b1c-4e52-8a47-1c6b2d9e5f30}")
	if err != nil || fmt.Sprintf("%02x%02x%02x", ourGUID[3], ourGUID[2], ourGUID[1]) != "3f0d5a" || g.Data1 != 0x3f0d5a7e || !bytes.Equal(ourGUID[8:], g.Data4[:]) {
		t.Fatal("not the adapter's GUID")
	}
	path := fmt.Sprintf(`Software\FasterNetTest%d`, os.Getpid()) // the user's own part of the registry
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, path)
	defer k.Close()
	now := func() []byte { b, _, _ := k.GetBinaryValue(sharingValue); return b }
	step := func(f func(registry.Key, string) error) {
		t.Helper()
		if err := f(registry.CURRENT_USER, path); err != nil {
			t.Fatal(err)
		}
	}
	other := bytes.Repeat([]byte{7}, 16)
	for _, before := range [][]byte{nil, other} {
		k.DeleteValue(sharingValue)
		if before != nil {
			k.SetBinaryValue(sharingValue, before)
		}
		step(shareOurs)
		step(shareOurs) // on again after a pause: must not remember our own as the old one
		if !bytes.Equal(now(), ourGUID) {
			t.Fatal("FasterNet is not shared")
		}
		step(shareAsBefore)
		step(shareAsBefore)
		if !bytes.Equal(now(), before) {
			t.Errorf("left %x, want %x", now(), before)
		}
	}
	step(shareOurs)
	k.SetBinaryValue(sharingValue, other) // the user chose another connection meanwhile
	step(shareAsBefore)
	if !bytes.Equal(now(), other) {
		t.Error("the user's own choice was undone")
	}
	if names, _ := k.ReadValueNames(0); len(names) != 1 {
		t.Errorf("left behind: %v", names)
	}
}
