# NetWeave Orchestration — Dependency Matrix

All versions below were verified against official release sources, `winget show`, or resolved lockfiles on **December 23, 2026**. No nightly, alpha, beta, or release-candidate dependencies are installed.

## 1. System & CLI Tooling

| Dependency | Pinned / Installed Version | Release Status | Official Source & Release URL | Notes / Provenance |
|---|---|---|---|---|
| Go | `1.27.5` | Stable | https://go.dev/dl/ | `winget`: `GoLang.Go` (`go1.27.5.windows-amd64.msi`) |
| WinLibs GCC / MinGW-w64 UCRT | `16.2.0-14.0.0-r3` | Stable | https://winlibs.com/ / https://github.com/brechtsanders/winlibs_mingw/releases | `winget`: `BrechtSanders.WinLibs.POSIX.UCRT` (POSIX threads, UCRT, x86_64) |
| Wails v3 CLI | `v3.0.0` | Stable (GA Oct 26, 2026) | https://v3.wails.io/ / https://github.com/wailsapp/wails/releases | Requires Go `1.26+`. Avoids `v3.2.0-nightly.*`. Installed via `go install ...@v3.0.0`. |
| `gopls` | `v0.25.0` | Stable (Dec 2026) | https://github.com/golang/tools/releases | Requires Go `1.27`. Official Go language server. |
| Delve (`dlv`) | `v1.28.0` | Stable | https://github.com/go-delve/delve/releases | Includes Go `1.27` compatibility fixes. |
| `govulncheck` | `v1.1.4` | Stable | https://github.com/golang/vuln/releases | Latest tagged release on `golang/vuln`. Works with `go1.27.5` and `https://vuln.go.dev` (note: `gopls v0.25.0` uses `golang.org/x/vuln v1.9.0` internally as a library dependency). |
| `iperf3` | `3.22.2` | Stable (Windows build) | Upstream source: https://github.com/esnet/iperf — Windows binaries: https://github.com/ar51an/iperf3-win-builds/releases | **Provenance note:** ESnet does not publish official Windows `.exe` binaries. `winget` package `ar51an.iPerf3` repackages unmodified ESnet `iperf3` source compiled via Cygwin with SHA-256 verification in `winget-pkgs`. |
| Wireshark (+ `tshark`) | `5.0.1` (`v5.0.1-0-ga9589dc5ca5d`) | Stable (Installed) | https://www.wireshark.org/ / https://wiresharkfoundation.org/ | `winget`: `WiresharkFoundation.Wireshark` (`Wireshark-5.0.1-x64.msi`). Installed cleanly after VC++ Redist upgrade. Does not bundle Npcap or USBPcap. |
| Node.js | `v24.18.0` (pre-installed) | Maintenance LTS | https://nodejs.org/ | Exceeds Vite requirement (`20.19+` / `22.12+`). Active LTS is `v26.15.1` (upgrade optional/not needed). |
| npm | `11.16.0` (pre-installed) | Stable | https://www.npmjs.com/ | Bundled with Node.js (preserved). |
| Git | `2.55.0.windows.3` (pre-installed) | Stable | https://git-scm.com/ | Preserved. |
| Microsoft Edge WebView2 | `159.0.4402.78` (pre-installed) | Evergreen Stable | https://developer.microsoft.com/en-us/microsoft-edge/webview2/ | Required by Wails v3 on Windows (preserved). |
| Npcap | Installed & Running (pre-installed) | Existing system driver | https://npcap.com/ | Preserved untouched. `wpcap.dll` reports `PACKAGE_VERSION_DLL` metadata. |
| VC++ Redistributable x64 | `14.52.37029.0` (upgraded from `14.51.36247.0`) | Stable (Released Nov 6, 2026) | https://learn.microsoft.com/cpp/windows/latest-supported-vc-redist | Official Microsoft `burn` installer, SHA-256 `9c02c9ed120f671b900e6b9471d890e3b2414117a7e53f4ae2e855466fa2b7c9`, installed with `/install /quiet /norestart`. Older 2008/2012/2013/x86 runtimes preserved. |

## 2. Active Project-Local Go Dependencies

### Root module (`go.mod` — `netweave.local/netweave`, Go `1.27.5`)
| Module | Resolved Version | Purpose | CGO Required? | Official URL |
|---|---|---|---|---|
| `golang.org/x/sys` | `v0.49.0` | Native Windows IP Helper API bindings (`GetAdaptersAddresses`, `GetIfEntry2Ex`) used by `P01` | **No** | https://pkg.go.dev/golang.org/x/sys |

*Note: `modernc.org/sqlite v1.64.0` and its 7 indirect dependencies were removed during `EXP01`–`EXP05` retirement (see [WORKSPACE_CLEANUP_REPORT.md](WORKSPACE_CLEANUP_REPORT.md)).*

## 3. Historical / Planned Dependencies (Validated in Phase 0A; Not in Active Root Module)

These versions were validated during retired `EXP03`–`EXP05` feasibility tests and remain documented baselines for future production implementation:

| Package | Validated Version | Purpose | Official URL |
|---|---|---|---|
| `modernc.org/sqlite` | `v1.64.0` | Pure-Go SQLite driver (`CGO_ENABLED=0` verified in retired `EXP03`) | https://pkg.go.dev/modernc.org/sqlite |
| `github.com/wailsapp/wails/v3` | `v3.0.0` | Desktop window, WebView2 binding, Go↔JS RPC & events | https://pkg.go.dev/github.com/wailsapp/wails/v3 |
| `svelte` | `5.63.0` | Reactive UI framework (JavaScript, Svelte 5 runes) | https://svelte.dev/ |
| `vite` | `8.4.5` | Dev server & production bundler | https://vite.dev/ |
| `@sveltejs/vite-plugin-svelte` | `7.4.0` | Svelte integration for Vite | https://github.com/sveltejs/vite-plugin-svelte |
| `@wailsio/runtime` | `3.0.0` | Wails v3 JS event & runtime bridge | https://v3.wails.io/ |
| `echarts` | `6.1.0` | Dynamic charting library (Apache ECharts) | https://echarts.apache.org/ |

*(No active `package.json`/`package-lock.json` remains in the repository until the production desktop UI is scaffolded.)*

## 4. Discrepancies vs Stage C Plan
- **Wails Svelte JS template:** Stage C noted Wails v3 might only bundle a TypeScript Svelte template; `wails3 init -l` confirmed an official **`svelte-js`** template IS built in. Note that the generated `frontend/` folder still includes `tsconfig.json` and `src/vite-env.d.ts` solely for optional editor intellisense; application code is plain JavaScript.
- **Wireshark installer & VC++ Redistributable:** `winget` ships the WiX `.msi` installer (`Wireshark-5.0.1-x64.msi`), not the NSIS `.exe`. It required upgrading `Microsoft.VCRedist.2015+.x64` (`14.51.36247.0` → `14.52.37029.0`), which completed with explicit approval and `/norestart`.
- **`go.mod` direct dependency:** Running `go mod tidy` promoted `modernc.org/sqlite v1.64.0` from `// indirect` to a direct dependency; `go mod verify` returned `all modules verified`.
- **Other versions:** Go `1.27.5`, WinLibs `16.2.0-14.0.0-r3`, Wails `v3.0.0`, and iPerf3 `3.22.2` matched Stage C with zero discrepancy.
