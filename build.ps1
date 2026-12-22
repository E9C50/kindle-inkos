# Build script for KindleInkOS (uses Go 1.23.12 for Linux 3.0.35 KPW3 kernel compatibility)
$ErrorActionPreference = 'Stop'
$env:GOTOOLCHAIN = 'go1.23.12'
$env:CGO_ENABLED = '0'

$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root

New-Item -ItemType Directory -Force -Path 'dist', 'dist/kindle-deploy/inkos/covers', 'dist/kindle-deploy/inkos/fonts', 'dist/kindle-deploy/extensions/inkos' | Out-Null

Write-Host '[1/4] Building Windows 1072x1448 Simulator (dist/inkos-sim.exe)...'
$env:GOOS = 'windows'; $env:GOARCH = 'amd64'
go build -ldflags='-s -w' -o 'dist/inkos-sim.exe' ./cmd/inkos

Write-Host '[2/4] Cross-compiling KPW3 static ARMv7 firmware (dist/inkos-arm)...'
$env:GOOS = 'linux'; $env:GOARCH = 'arm'; $env:GOARM = '7'
go build -ldflags='-s -w' -o 'dist/inkos-arm' ./cmd/inkos

Write-Host '[3/4] Cross-compiling optional Linux server probe (dist/server-probe-linux-amd64)...'
$env:GOOS = 'linux'; $env:GOARCH = 'amd64'
go build -ldflags='-s -w' -o 'dist/server-probe-linux-amd64' ./tools/server-probe

Write-Host '[4/4] Assembling ready-to-copy Kindle USB deployment package (dist/kindle-deploy/)...'
Copy-Item 'dist/inkos-arm' 'dist/kindle-deploy/inkos/inkos-arm' -Force
Copy-Item 'config.example.json' 'dist/kindle-deploy/inkos/config.example.json' -Force
if (Test-Path 'config.json') {
    Copy-Item 'config.json' 'dist/kindle-deploy/inkos/config.json' -Force
} else {
    Copy-Item 'config.example.json' 'dist/kindle-deploy/inkos/config.json' -Force
}
Copy-Item 'events.sample.json' 'dist/kindle-deploy/inkos/events.sample.json' -Force
Copy-Item 'deploy/kpw3/inkos.sh' 'dist/kindle-deploy/inkos/inkos.sh' -Force
Copy-Item 'deploy/kpw3/toggle_autostart.sh' 'dist/kindle-deploy/inkos/toggle_autostart.sh' -Force
Copy-Item 'deploy/kpw3/install_standalone_boot.sh' 'dist/kindle-deploy/inkos/install_standalone_boot.sh' -Force
Copy-Item 'deploy/kpw3/uninstall_standalone_boot.sh' 'dist/kindle-deploy/inkos/uninstall_standalone_boot.sh' -Force
Copy-Item 'deploy/kpw3/upstart/inkos-autostart.conf' 'dist/kindle-deploy/inkos/inkos-autostart.conf' -Force
Copy-Item 'deploy/kpw3/upstart/kindle-inkos-standalone.conf' 'dist/kindle-deploy/inkos/kindle-inkos-standalone.conf' -Force
Copy-Item 'deploy/kpw3/kual/inkos/*' 'dist/kindle-deploy/extensions/inkos/' -Force

# Convert shell scripts & upstart conf to LF line endings for Linux
foreach ($f in @(
    'dist/kindle-deploy/inkos/inkos.sh',
    'dist/kindle-deploy/inkos/toggle_autostart.sh',
    'dist/kindle-deploy/inkos/install_standalone_boot.sh',
    'dist/kindle-deploy/inkos/uninstall_standalone_boot.sh',
    'dist/kindle-deploy/inkos/inkos-autostart.conf',
    'dist/kindle-deploy/inkos/kindle-inkos-standalone.conf'
)) {
    $txt = (Get-Content -Raw $f) -replace "`r`n", "`n"
    [System.IO.File]::WriteAllText((Resolve-Path $f).Path, $txt, (New-Object System.Text.UTF8Encoding($false)))
}

Write-Host 'Build complete! Artifacts:'
Get-ChildItem 'dist' -File | Select-Object Name, Length | Format-Table -AutoSize
