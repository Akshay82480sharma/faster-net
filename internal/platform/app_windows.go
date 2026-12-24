package platform

import (
	"os"
	"os/exec"
)

// OpenDesktopApp launches the unified FasterNet dashboard in standalone desktop application mode.
func OpenDesktopApp() {
	edgePath := `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`
	if _, err := os.Stat(edgePath); err == nil {
		_ = exec.Command(edgePath, "--app=http://127.0.0.1:42424", "--window-size=1100,760", "--app-id=fasternet").Start()
		return
	}
	chromePath := `C:\Program Files\Google\Chrome\Application\chrome.exe`
	if _, err := os.Stat(chromePath); err == nil {
		_ = exec.Command(chromePath, "--app=http://127.0.0.1:42424", "--window-size=1100,760", "--app-id=fasternet").Start()
		return
	}
	_ = exec.Command("cmd", "/c", "start", "http://127.0.0.1:42424").Start()
}
