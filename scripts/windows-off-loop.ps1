# Turns merging on and off many times and shows where it is stuck if turning off hangs.
param([string]$Bin = 'dist\faster-net.exe', [int]$Rounds = 12)
$ErrorActionPreference = 'Continue'
$Bin = (Resolve-Path $Bin).Path
$slowest = 0
for ($n = 1; $n -le $Rounds; $n++) {
    $s = Join-Path $env:TEMP "fn-off-$n"; $log = "$s\faster-net.log"
    $p = Start-Process $Bin -ArgumentList 'run', '-state-dir', $s, '-log', $log, '-stats', '0', '-for', '120s' -PassThru -WindowStyle Hidden
    $on = $false
    for ($i = 0; $i -lt 60 -and -not $on; $i++) { Start-Sleep -Milliseconds 500; $on = (& $Bin status -state-dir $s 2>$null | Out-String) -match 'is ON' }
    if (-not $on) { Write-Host "round ${n}: did not turn on"; Get-Content $log -Tail 30; exit 2 }
    Start-Sleep 4
    try { $null = Invoke-WebRequest https://example.com -UseBasicParsing -TimeoutSec 8 } catch { Write-Host "round ${n}: HTTPS failed: $_" }
    $t = [Diagnostics.Stopwatch]::StartNew()
    New-Item -ItemType File -Force "$s\ctl\off" | Out-Null
    while (-not $p.HasExited -and $t.Elapsed.TotalSeconds -lt 5) { Start-Sleep -Milliseconds 100 }
    if (-not $p.HasExited) {
        Write-Host "round ${n}: HANG"
        Get-Content $log | Out-Host
        for ($i = 0; $i -lt 15; $i++) { Start-Sleep 1; Write-Host "still there after $([int]$t.Elapsed.TotalSeconds) s: $(-not $p.HasExited)" }
        exit 1
    }
    $slowest = [Math]::Max($slowest, $t.Elapsed.TotalSeconds)
    Write-Host ("round {0}: off in {1:N1} s" -f $n, $t.Elapsed.TotalSeconds)
}
Write-Host ("ALL {0} ROUNDS PASSED, slowest {1:N1} s" -f $Rounds, $slowest)
