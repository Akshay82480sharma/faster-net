//go:build !windows

package platform

// OpenDesktopApp opens the dashboard in the default browser.
func OpenDesktopApp() { _ = OpenURL("http://127.0.0.1:42424") }
