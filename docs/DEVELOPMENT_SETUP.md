# NetWeave Orchestration — Development Setup Guide

This guide documents every Phase 0 setup step reproducibly for Windows 11 (and notes the Linux/Kali equivalents).

## 1. Why Each Tool Is Installed

- **Go (`1.27.5`):** Compiles the NetWeave backend, networking code, tests, and Wails host binary. Uses explicit error returns, goroutines, channels, and `context` cancellation.
- **WinLibs GCC / MinGW-w64 UCRT (`16.2.0`):** C compiler needed on Windows for `go test -race` (the data race detector) and any future CGO builds. Not required for pure-Go SQLite (`modernc.org/sqlite`).
- **Wails v3 CLI (`v3.0.0`):** Scaffolds, develops (`wails3 dev`), generates Go-to-JS bindings, and builds native desktop windows using the OS webview (WebView2 on Windows, WebKitGTK on Linux).
- **`gopls` (`v0.25.0`):** Official Go language server providing autocomplete, jump-to-definition, and inline diagnostics in editors.
- **Delve (`dlv` `1.28.0`):** Official Go debugger for breakpoints and step-through inspection.
- **`govulncheck` (`v1.1.4`):** Scans Go module dependencies against the official Go vulnerability database (`https://vuln.go.dev`).
- **`iperf3` (`3.22.2`):** Controlled TCP/UDP bandwidth testing tool (only run against authorized servers you control).
- **Wireshark / `tshark` (`5.0.1`):** Packet capture and protocol inspection (`C:\Program Files\Wireshark\`; installed via MSI after upgrading VC++ Redistributable x64 to `14.52.37029.0`).
- **Wails v3 + Svelte 5 (JS) + Apache ECharts (`exp04_wails_svelte_echarts`):** Automated builds + **user-observed manual PASS** (window render, `Call Go Ping`, live events, ECharts graph, pause/resume, resize, clean shutdown, `wails3 dev` hot reload).
- **Node.js (`v24.18.0`) + npm (`11.16.0`):** Installs and runs Vite and Svelte 5 frontend tooling.
- **Root `go.mod` (`netweave.local/netweave`):** Currently requires **only** `golang.org/x/sys v0.49.0` (used by `P01`). `modernc.org/sqlite` (`v1.64.0`) was removed during `EXP01`–`EXP05` retirement and will be re-added when persistence implementation begins.

## 2. Exact Windows Installation Commands (Executed in Phase 0)

```powershell
# 1. Core toolchain (system-level via winget; exact versions pinned)
winget install --id GoLang.Go --exact --version 1.27.5 --source winget --accept-package-agreements --accept-source-agreements
winget install --id BrechtSanders.WinLibs.POSIX.UCRT --exact --version 16.2.0-14.0.0-r3 --source winget --accept-package-agreements --accept-source-agreements
winget install --id ar51an.iPerf3 --exact --version 3.22.2 --source winget --accept-package-agreements --accept-source-agreements

# 2. Refresh PATH in current PowerShell session (or open a new terminal)
$env:Path = [System.Environment]::GetEnvironmentVariable("Path","Machine") + ";" + [System.Environment]::GetEnvironmentVariable("Path","User")

# 3. Go CLI tools (pinned stable releases; installed to %USERPROFILE%\go\bin)
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0
go install golang.org/x/tools/gopls@v0.25.0
go install github.com/go-delve/delve/cmd/dlv@v1.28.0
go install golang.org/x/vuln/cmd/govulncheck@v1.1.4
```

### Go Environment Verification
```powershell
go version
go env GOROOT GOPATH GOMODCACHE CGO_ENABLED GOOS GOARCH
wails3 version
wails3 doctor
gopls version
dlv version
govulncheck -version
gcc --version
iperf3 --version
```

### Verified `go env` Baseline
- `GOROOT`: `C:\Program Files\Go`
- `GOPATH`: `<USER_HOME>\go`
- `GOMODCACHE`: `<USER_HOME>\go\pkg\mod`
- `GOOS` / `GOARCH`: `windows` / `amd64`
- `<USER_HOME>\go\bin` is already on the user `PATH` (added by the Go installer).

## 3. Running Active Experiment (`P01`)

Run all commands from `<PROJECT_ROOT>`:

```powershell
# P01: Read-only native Windows interface discovery & classification
go run ./experiments/p01_interface_identification
go run ./experiments/p01_interface_identification --json

# Static checks, unit tests, and data-race detector (requires WinLibs GCC on PATH)
gofmt -l ./experiments/p01_interface_identification
go vet ./...
$env:CGO_ENABLED = "1"
go test -race -count=1 -v ./...
govulncheck ./...
```

### Historical Phase 0A Commands (Retired — Do Not Run on Clean Baseline)

> `EXP01`–`EXP05` were retired after validation and removed from the active tree (preserved locally under Git tag `archive/exp01-05-retired`). The commands below are retained solely as a historical reproduction reference:
> - `exp01_go_fundamentals`: `go run ./experiments/exp01_go_fundamentals`
> - `exp02_iface_discovery`: `go run ./experiments/exp02_iface_discovery`
> - `exp03_sqlite`: `$env:CGO_ENABLED="0"; go run ./experiments/exp03_sqlite`
> - `exp04_wails_svelte_echarts`: `wails3 generate bindings -clean=true`, `npm install && npm run build`, `go build -tags production -ldflags="-H windowsgui -s -w" -o bin\exp04_smoke.exe .`

## 4. Editor Configuration

Project-local settings are in `.vscode/settings.json` (enables `gopls`, `gofmt`, `go vet`, and `-v -race` test flags). Visual Studio Code itself is not currently installed in standard paths on this machine; when installed, install the official Go (`golang.go`) and Svelte (`svelte.svelte-vscode`) extensions.

## 5. Wireshark 5.0.1 Resolution (Completed)

Wireshark `5.0.1` MSI initially failed with exit code `1603` because the installed `Microsoft.VCRedist.2015+.x64` (`14.51.36247.0`) was older than required (`14.52.37025`). After explicit approval, the official Microsoft Redistributable was upgraded with `/norestart` (preserving all other VC++ runtimes) and Wireshark `5.0.1` installed cleanly without touching Npcap or installing USBPcap:

```powershell
winget upgrade --id Microsoft.VCRedist.2015+.x64 --exact --version 14.52.37029.0 --source winget --override "/install /quiet /norestart" --accept-package-agreements --accept-source-agreements
winget install --id WiresharkFoundation.Wireshark --exact --version 5.0.1 --source winget --accept-package-agreements --accept-source-agreements
& "C:\Program Files\Wireshark\tshark.exe" --version
& "C:\Program Files\Wireshark\tshark.exe" -D   # enumerate capture interfaces only (no capture)
```
*Note:* `C:\Program Files\Wireshark` is not currently on `PATH`; invoke `tshark.exe` by full path or add it manually if desired.

## 6. Rollback / Removal Instructions

```powershell
# Remove winget-installed packages
winget uninstall --id GoLang.Go
winget uninstall --id BrechtSanders.WinLibs.POSIX.UCRT
winget uninstall --id ar51an.iPerf3
winget uninstall --id WiresharkFoundation.Wireshark

# Remove Go CLI tools
Remove-Item "$env:USERPROFILE\go\bin\wails3.exe"
Remove-Item "$env:USERPROFILE\go\bin\gopls.exe"
Remove-Item "$env:USERPROFILE\go\bin\dlv.exe"
Remove-Item "$env:USERPROFILE\go\bin\govulncheck.exe"
```
Do **not** remove `Node.js`, `Git`, `WebView2`, or `Npcap` — they pre-dated Phase 0.
