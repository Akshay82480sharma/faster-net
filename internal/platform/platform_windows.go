package platform

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func IsAdmin() bool { return windows.GetCurrentProcessToken().IsElevated() }

// SingleInstance is false if another faster-net (run or tray) already owns the TUN.
// The mutex handle is intentionally kept for the life of the process.
func SingleInstance() bool {
	name, _ := windows.UTF16PtrFromString(`Global\faster-net`)
	_, err := windows.CreateMutex(nil, false, name)
	return err != windows.ERROR_ALREADY_EXISTS
}

// InstanceRunning reports whether an (elevated) faster-net holds the mutex. From a normal shell
// OpenMutex is denied rather than succeeding, which also means it exists.
func InstanceRunning() bool {
	name, _ := windows.UTF16PtrFromString(`Global\faster-net`)
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name)
	if err == nil {
		windows.CloseHandle(h)
		return true
	}
	return err == windows.ERROR_ACCESS_DENIED
}

// RedirectStd points stdout/stderr (including the runtime's panic output and the TUN library's
// logger) at f, for the hidden elevated process that has no console.
func RedirectStd(f *os.File) {
	os.Stdout, os.Stderr = f, f
	log.SetOutput(f) // the std logger captured the old stderr at init; the tray library logs through it
	windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, windows.Handle(f.Fd()))
	windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd()))
}

// IsDoubleClicked reports whether the process was started by a double-click in File Explorer
// (i.e. it is the only process attached to this console). Not when it was started with a hidden window:
// there it would wait for Enter for ever, and a new faster-net would find it still running.
func IsDoubleClicked() bool {
	var si windows.StartupInfo
	if windows.GetStartupInfo(&si) == nil && si.Flags&windows.STARTF_USESHOWWINDOW != 0 && si.ShowWindow == windows.SW_HIDE {
		return false
	}
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	getConsoleProcessList := kernel32.NewProc("GetConsoleProcessList")
	var pids [2]uint32
	r, _, _ := getConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), 2)
	return r <= 1
}

// RelaunchElevated re-runs this exe with the given args behind a UAC prompt and returns once it
// has started.
func RelaunchElevated(args []string, hidden bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = windows.EscapeArg(a)
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	params, _ := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	show := int32(windows.SW_SHOWNORMAL)
	if hidden {
		show = windows.SW_HIDE
	}

	var hwnd windows.Handle
	if r, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call(); r != 0 {
		hwnd = windows.Handle(r)
	} else if r, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("GetForegroundWindow").Call(); r != 0 {
		hwnd = windows.Handle(r) // the dashboard: a prompt for a background program only flashes on the taskbar
	}

	err = windows.ShellExecute(hwnd, verb, file, params, dir, show)
	if err == nil {
		return nil
	}
	if errors.Is(err, windows.ERROR_CANCELLED) { // the user said no: don't ask a second time
		return err
	}

	// Fallback: PowerShell Start-Process elevation
	psArgs := fmt.Sprintf(`Start-Process -FilePath "%s" -ArgumentList "%s" -Verb RunAs`, exe, strings.Join(args, " "))
	if hidden {
		psArgs += " -WindowStyle Hidden"
	}
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", psArgs)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if psErr := cmd.Run(); psErr == nil {
		return nil
	}

	return err
}

// OpenURL shows url in the default browser. explorer.exe hands it to the shell, which runs as the
// signed-in user: the tray is elevated, and a browser started from there would be elevated too and
// could not reach the browser that is already open. DETACHED_PROCESS keeps it off our console, which
// would otherwise make a console window appear next to the tray.
func OpenURL(url string) error {
	cmd := exec.Command("explorer.exe", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // explorer exits at once, but reap it either way
	return nil
}
