package tun

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"faster-net/internal/logx"
)

// Windows keeps a name for every network it has seen and shows it in the network icon's tooltip and in
// Settings. It ties the name to the adapter's GUID, which stays the same, so a name given by an earlier
// build ("net-merge") would stay for good, and renaming the adapter doesn't change it. This names the
// network through Windows' Network List Manager, which shows the new name at once.
const networkName = "FasterNet"

var (
	clsidNetworkListManager = windows.GUID{Data1: 0xDCB00C01, Data2: 0x570F, Data3: 0x4A9B, Data4: [8]byte{0x8D, 0x69, 0x19, 0x9F, 0xDB, 0xA5, 0x72, 0x3B}}
	iidNetworkListManager   = windows.GUID{Data1: 0xDCB00000, Data2: 0x570F, Data3: 0x4A9B, Data4: [8]byte{0x8D, 0x69, 0x19, 0x9F, 0xDB, 0xA5, 0x72, 0x3B}}

	ole32                = windows.NewLazySystemDLL("ole32.dll")
	oleaut32             = windows.NewLazySystemDLL("oleaut32.dll")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procSysAllocString   = oleaut32.NewProc("SysAllocString")
	procSysFreeString    = oleaut32.NewProc("SysFreeString")
)

// Places in the vtables of netlistmgr.h. The first seven are IUnknown's and IDispatch's.
const (
	comRelease               = 2
	nlmGetNetworkConnections = 9  // INetworkListManager
	enumNext                 = 8  // IEnumNetworkConnections
	connGetNetwork           = 7  // INetworkConnection
	connGetAdapterID         = 12 // INetworkConnection
	networkGetName           = 7  // INetwork
	networkSetName           = 8  // INetwork
)

type comObject struct{ vtable *[16]uintptr }

// call must stay uintptrescapes: callers pass pointers to their locals as uintptr.
//
//go:uintptrescapes
//go:noinline
func (o *comObject) call(index int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.vtable[index], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(r) < 0 {
		return windows.Errno(uint32(r))
	}
	return nil
}

func (o *comObject) release() { o.call(comRelease) }

// nameNetwork names our adapter's network. Windows needs a few seconds to identify the network of a new
// adapter and may settle on its stored name only then, so it looks again for a while.
func nameNetwork(adapter windows.GUID) {
	var err error
	for range 15 {
		if _, err = renameNetwork(adapter, networkName); err != nil {
			err = fmt.Errorf("naming the network: %w", err)
		}
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		logx.Printf("note: Windows may show FasterNet's network under an old name: %v\n", err)
	}
}

// renameNetwork gives the network of one adapter a name, and returns the name it had. It returns "" if
// Windows doesn't list the adapter (yet).
func renameNetwork(adapter windows.GUID, name string) (old string, err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if e := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); e == nil || e == syscall.Errno(1) { // 1: S_FALSE, already done
		defer windows.CoUninitialize()
	}
	var manager, list *comObject
	const clsctxAll = 0x17
	r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidNetworkListManager)), 0, clsctxAll,
		uintptr(unsafe.Pointer(&iidNetworkListManager)), uintptr(unsafe.Pointer(&manager)))
	if int32(r) < 0 {
		return "", windows.Errno(uint32(r))
	}
	defer manager.release()
	if err := manager.call(nlmGetNetworkConnections, uintptr(unsafe.Pointer(&list))); err != nil {
		return "", err
	}
	defer list.release()
	for {
		var conn *comObject
		var got uint32
		if err := list.call(enumNext, 1, uintptr(unsafe.Pointer(&conn)), uintptr(unsafe.Pointer(&got))); err != nil {
			return "", err
		}
		if got == 0 || conn == nil {
			return "", nil
		}
		var id windows.GUID
		if err := conn.call(connGetAdapterID, uintptr(unsafe.Pointer(&id))); err != nil || id != adapter {
			conn.release()
			continue
		}
		defer conn.release()
		return setName(conn, name)
	}
}

func setName(conn *comObject, name string) (old string, err error) {
	var network *comObject
	if err := conn.call(connGetNetwork, uintptr(unsafe.Pointer(&network))); err != nil {
		return "", err
	}
	defer network.release()
	var was *uint16
	if err := network.call(networkGetName, uintptr(unsafe.Pointer(&was))); err != nil {
		return "", err
	}
	old = windows.UTF16PtrToString(was)
	procSysFreeString.Call(uintptr(unsafe.Pointer(was)))
	if old == name {
		return old, nil
	}
	text, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return old, err
	}
	bstr, _, _ := procSysAllocString.Call(uintptr(unsafe.Pointer(text)))
	if bstr == 0 {
		return old, windows.ERROR_NOT_ENOUGH_MEMORY
	}
	defer procSysFreeString.Call(bstr)
	return old, network.call(networkSetName, bstr)
}
