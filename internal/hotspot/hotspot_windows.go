package hotspot

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"faster-net/internal/logx"
)

var (
	hotspotMu    sync.Mutex
	cachedStatus *Status
)

const psBody = `
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$asTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`" + `1' })[0]
$asTaskAction = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' })[0]

function AwaitOp($WinRtTask, $ResultType) {
    $asTask = $asTaskGeneric.MakeGenericMethod($ResultType)
    $netTask = $asTask.Invoke($null, @($WinRtTask))
    $netTask.Wait(10000) | Out-Null
    $netTask.Result
}

function AwaitAct($WinRtTask) {
    $netTask = $asTaskAction.Invoke($null, @($WinRtTask))
    $netTask.Wait(10000) | Out-Null
}

[Windows.Networking.Connectivity.NetworkInformation, Windows.Networking.Connectivity, ContentType=WindowsRuntime] | Out-Null
[Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager, Windows.Networking.NetworkOperators, ContentType=WindowsRuntime] | Out-Null
[Windows.Networking.NetworkOperators.NetworkOperatorTetheringOperationResult, Windows.Networking.NetworkOperators, ContentType=WindowsRuntime] | Out-Null

$profiles = [Windows.Networking.Connectivity.NetworkInformation]::GetConnectionProfiles()
$fasternet = $profiles | Where-Object { $_.ProfileName -eq "faster-net" }
$targetProfile = if ($fasternet) { $fasternet } else { [Windows.Networking.Connectivity.NetworkInformation]::GetInternetConnectionProfile() }

if (-not $targetProfile) {
    @{ supported = $false; success = $false; error = "No network connection profile found to share" } | ConvertTo-Json -Compress
    exit
}

try {
    $mgr = [Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager]::CreateFromConnectionProfile($targetProfile)
    
    # Make Windows share FasterNet's connection, also when the hotspot is switched on in Windows itself.
    if ($fasternet -and ($Action -eq "Bond" -or $Action -eq "Start")) {
        try {
            $nmGuid = [Guid]::Parse("{3F0D5A7E-9B1C-4E52-8A47-1C6B2D9E5F30}")
            Set-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Services\icssvc\Settings" -Name "PreferredPublicInterface" -Value $nmGuid.ToByteArray() -ErrorAction SilentlyContinue
        } catch {}
    }

    if ($Action -eq "Configure") {
        $apConfig = $mgr.GetCurrentAccessPointConfiguration()
        if ($SSID) { $apConfig.Ssid = $SSID }
        if ($Password) { $apConfig.Passphrase = $Password }
        AwaitAct ($mgr.ConfigureAccessPointAsync($apConfig))
    }

    if ($Action -eq "Bond") {
        if ($mgr.TetheringOperationalState -eq [Windows.Networking.NetworkOperators.TetheringOperationalState]::On) {
            AwaitOp ($mgr.StopTetheringAsync()) ([Windows.Networking.NetworkOperators.NetworkOperatorTetheringOperationResult]) | Out-Null
            Start-Sleep -Milliseconds 600
        }
        $res = AwaitOp ($mgr.StartTetheringAsync()) ([Windows.Networking.NetworkOperators.NetworkOperatorTetheringOperationResult])
        if ($res.Status -ne [Windows.Networking.NetworkOperators.TetheringOperationStatus]::Success) {
            @{ supported = $true; success = $false; error = "Bond failed: $($res.Status)" } | ConvertTo-Json -Compress
            exit
        }
    }

    if ($Action -eq "Start") {
        if ($mgr.TetheringOperationalState -ne [Windows.Networking.NetworkOperators.TetheringOperationalState]::On) {
            $res = AwaitOp ($mgr.StartTetheringAsync()) ([Windows.Networking.NetworkOperators.NetworkOperatorTetheringOperationResult])
            if ($res.Status -ne [Windows.Networking.NetworkOperators.TetheringOperationStatus]::Success) {
                @{ supported = $true; success = $false; error = "StartTethering failed: $($res.Status) $($res.AdditionalErrorCode)" } | ConvertTo-Json -Compress
                exit
            }
        }
    }

    if ($Action -eq "Stop") {
        if ($mgr.TetheringOperationalState -ne [Windows.Networking.NetworkOperators.TetheringOperationalState]::Off) {
            $res = AwaitOp ($mgr.StopTetheringAsync()) ([Windows.Networking.NetworkOperators.NetworkOperatorTetheringOperationResult])
            if ($res.Status -ne [Windows.Networking.NetworkOperators.TetheringOperationStatus]::Success) {
                @{ supported = $true; success = $false; error = "StopTethering failed: $($res.Status) $($res.AdditionalErrorCode)" } | ConvertTo-Json -Compress
                exit
            }
        }
    }

    $apConfig = $mgr.GetCurrentAccessPointConfiguration()
    $stateStr = $mgr.TetheringOperationalState.ToString()
    @{
        supported = $true
        success = $true
        state = $stateStr
        is_on = ($stateStr -eq "On")
        profile_name = $targetProfile.ProfileName
        ssid = $apConfig.Ssid
        passphrase = $apConfig.Passphrase
        band = $apConfig.Band.ToString()
        client_count = $mgr.ClientCount
        max_clients = $mgr.MaxClientCount
    } | ConvertTo-Json -Compress
} catch {
    @{ supported = $false; success = $false; error = $_.Exception.Message } | ConvertTo-Json -Compress
}
`

func escapePS(s string) string {
	s = strings.ReplaceAll(s, "`", "``")
	s = strings.ReplaceAll(s, "$", "`$")
	s = strings.ReplaceAll(s, "\"", "`\"")
	return s
}

func runPowerShellAction(action string, ssid string, password string) (*Status, error) {
	script := fmt.Sprintf("$Action = \"%s\"; $SSID = \"%s\"; $Password = \"%s\";\n%s",
		escapePS(action), escapePS(ssid), escapePS(password), psBody)

	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}

	out, err := cmd.CombinedOutput()
	if err != nil {
		logx.Printf("hotspot action %s error: %v, output: %s\n", action, err, string(out))
		return nil, fmt.Errorf("powershell execution failed: %w", err)
	}

	trimmed := strings.TrimSpace(string(out))
	// Look for JSON object in output
	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start == -1 || end == -1 || end <= start {
		return nil, fmt.Errorf("invalid json output from hotspot command: %s", trimmed)
	}

	var status Status
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &status); err != nil {
		return nil, fmt.Errorf("failed to parse hotspot json: %w", err)
	}

	return &status, nil
}

// statusAge is how old an answer may be. Asking starts PowerShell and takes about a second.
const statusAge = 15 * time.Second

// latest is the last answer, for callers that must not wait, like the tray's menu loop.
var latest struct {
	sync.Mutex
	st   *Status
	at   time.Time
	busy bool
}

// GetStatus returns the Mobile Hotspot's status. Without forceRefresh it answers at once with what was
// last known, and asks Windows again in the background when that is old.
func GetStatus(forceRefresh bool) (*Status, error) {
	if forceRefresh {
		return askStatus()
	}
	latest.Lock()
	defer latest.Unlock()
	if time.Since(latest.at) > statusAge && !latest.busy {
		latest.busy = true
		go func() {
			askStatus()
			latest.Lock()
			latest.at, latest.busy = time.Now(), false
			latest.Unlock()
		}()
	}
	if latest.st == nil {
		return &Status{Error: "checking"}, nil
	}
	return latest.st, nil
}

func remember(st *Status) {
	latest.Lock()
	latest.st, latest.at = st, time.Now()
	latest.Unlock()
}

func askStatus() (*Status, error) {
	hotspotMu.Lock()
	defer hotspotMu.Unlock()
	st, err := runPowerShellAction("Status", "", "")
	if err != nil {
		if cachedStatus != nil {
			return cachedStatus, nil
		}
		return &Status{Supported: false, Error: err.Error()}, nil
	}

	cachedStatus = st
	remember(st)
	return st, nil
}

// Bond re-anchors the Mobile Hotspot to share faster-net (combined speed) across all connected devices.
func Bond() (*Status, error) {
	hotspotMu.Lock()
	defer hotspotMu.Unlock()

	st, err := runPowerShellAction("Bond", "", "")
	if err != nil {
		return nil, err
	}
	cachedStatus = st
	remember(st)
	return st, nil
}

// Start enables Windows Mobile Hotspot sharing from faster-net.
func Start() (*Status, error) {
	hotspotMu.Lock()
	defer hotspotMu.Unlock()

	st, err := runPowerShellAction("Start", "", "")
	if err != nil {
		return nil, err
	}
	cachedStatus = st
	remember(st)
	return st, nil
}

// Stop disables Windows Mobile Hotspot sharing.
func Stop() (*Status, error) {
	hotspotMu.Lock()
	defer hotspotMu.Unlock()

	st, err := runPowerShellAction("Stop", "", "")
	if err != nil {
		return nil, err
	}
	cachedStatus = st
	remember(st)
	return st, nil
}

// Configure updates the SSID and Password of the Hotspot.
func Configure(ssid, password string) (*Status, error) {
	hotspotMu.Lock()
	defer hotspotMu.Unlock()

	st, err := runPowerShellAction("Configure", ssid, password)
	if err != nil {
		return nil, err
	}
	cachedStatus = st
	remember(st)
	return st, nil
}
