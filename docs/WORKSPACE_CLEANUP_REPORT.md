# NetWeave Orchestration — Workspace Cleanup Report

**Cleanup Date:** December 24, 2026<br>
**Workspace:** `<PROJECT_ROOT>`<br>
**Decision:** All Phase 0 smoke tests (`EXP01`–`EXP04`) and the experimental Command Center (`EXP05`) are **retired**. A new production UI will be designed independently later; no `EXP05` code was migrated to production directories.

---

## 1. Removed Directories and Files
- `experiments/exp01_go_fundamentals/` — **Fully removed** (`2` files, `0.00 MB`)
- `experiments/exp02_iface_discovery/` — **Fully removed** (`1` file, `0.00 MB`)
- `experiments/exp03_sqlite/` — **Fully removed** (`1` file, `0.00 MB`)
- `experiments/exp04_wails_svelte_echarts/` — **Source, bindings, assets, tests, configs, executables, and build outputs completely removed** (was `146.44 MB`, `3,225` files). *1 locked file remains (see §6).*
- `experiments/exp05_command_center/` — **Source, bindings, assets, tests, configs, executables, and build outputs completely removed** (was `125.07 MB`, `3,243` files). *1 locked file remains (see §6).*
- Verified no `%APPDATA%\NetWeaveExp05` config directory existed and no `exp04`/`exp05` processes were running.

## 2. Preserved Directories and Files
- **`experiments/p01_interface_identification/`** (`8` files, `0.04 MB`) — intact and verified (`go vet`, `go test -race`, `govulncheck`, `--json`).
- **All documentation preserved as historical engineering references:**
  - `docs/ENVIRONMENT_AUDIT.md`, `docs/DEVELOPMENT_SETUP.md`, `docs/DEPENDENCY_MATRIX.md`, `docs/PLATFORM_COMPATIBILITY.md`, `docs/PHASE_0_REPORT.md`, `docs/PHASE_0B_FEASIBILITY_PLAN.md`
  - `docs/ui-audit/*` (`7` reports)
  - `docs/command-center/*` (`7` reports, marked retired)
  - `NetWeave_Independent_Architecture_Audit.pdf` (`673,001 B`, untouched and gitignored)
- **Root config & empty production directories:** `.gitignore`, `.vscode/settings.json`, `README.md`, `go.mod`, `go.sum`, and all `10` empty production directories (`cmd/`, `internal/`, `desktop/`, `browser-extension/`, `contracts/`, `tests/`, `benchmarks/`, `scripts/`, `configs/`, `packaging/` — all `0` items).

## 3. Removed Dependencies
Root `go.mod` after `go mod tidy` (and `go mod verify` → `all modules verified`):
- **Removed (no longer used by any retained code):** `modernc.org/sqlite v1.64.0` and its 7 indirect dependencies (`dustin/go-humanize`, `google/uuid`, `mattn/go-isatty`, `ncruces/go-strftime`, `remyoudompheng/bigfft`, `modernc.org/libc`, `modernc.org/mathutil`, `modernc.org/memory`). *(Still cached in `GOMODCACHE` if needed in future phases.)*
- **Retained:** `golang.org/x/sys v0.49.0` (required by `P01`).
- **Approved system dev tools preserved untouched:** `go1.27.5`, `wails3 v3.0.0`, `node v24.18.0`, `gcc 16.2.0`, `iperf3 3.22.2`, `tshark`/`Wireshark 5.0.1`, `npcap Running`.

## 4. Disk Space Recovered
- Before cleanup: `83.48 GB` free on `C:`
- After cleanup: **`83.68 GB` free on `C:`** (**~`0.20 GB` / `~219 MB` recovered immediately**).
- Additional `~52.6 MB` will be freed once the 2 locked `.node` files (below) are released and deleted.

## 5. Recovery Procedure (Local Git Snapshot — No Remote)
Before deleting any file, a clean local Git commit and annotated tag were created:
- **Tag:** `archive/exp01-05-retired` (on local `main`; **no Git remote exists**, nothing pushed)
- **Verified exclusions:** `NetWeave_Independent_Architecture_Audit.pdf` (`false`), `node_modules` (`false`), `*.exe` (`false`), secrets (none staged).
- **Verified read-back:** `git show archive/exp01-05-retired:experiments/exp05_command_center/go.mod` returned valid contents.
- **How to restore any retired experiment locally:**
  ```powershell
  git checkout archive/exp01-05-retired -- experiments/exp05_command_center
  cd experiments/exp05_command_center/frontend
  npm ci
  ```

## 6. Remaining Blockers / Locked Files
| Severity | Item | Root Cause | Solution |
|---|---|---|---|
| **Minor** | 2 leftover native DLL stubs: `experiments/exp04_wails_svelte_echarts/frontend/node_modules/@rolldown/binding-win32-x64-msvc/rolldown-binding.win32-x64-msvc.node` and `experiments/exp05_command_center/frontend/node_modules/@rolldown/binding-win32-x64-msvc/rolldown-binding.win32-x64-msvc.node` (`27.58 MB` each) | `Access denied` when deleting (normal ACL `Authenticated Users:(I)(M)` — locked by a non-`node.exe` external handle, e.g., Windows Defender / IDE / indexer). No source files, binaries, or configs remain beside them. | Close IDE/file-indexer or reboot, then delete the two empty leftover dirs: `Remove-Item -Recurse -Force experiments\exp04_wails_svelte_echarts, experiments\exp05_command_center` |

## 7. P01 & Environment Verification
- `go vet ./experiments/p01_interface_identification` → exit `0`
- `go test -v -race ./experiments/p01_interface_identification` → **3/3 PASS**
- `govulncheck ./experiments/p01_interface_identification` → **0 vulnerabilities** (exit `0`)
- `go run ./experiments/p01_interface_identification --json` → valid JSON (`stdCount=7`, `nativeCount=7`, `interfaces=7`, `warnings=0`)
- `go mod verify` → **`all modules verified`**
- **Network settings unchanged:** default route remains `Wi-Fi` (`ifIndex 9` → `<gateway-sanitized>`, RFC 5737 doc placeholder `192.0.2.1`, metric `0`); Npcap `Running`.

## 8. Final Workspace Tree (Source & Docs)
```text
NetWeave/
├── .gitignore
├── .vscode/settings.json
├── go.mod                  # module netweave.local/netweave (golang.org/x/sys v0.49.0)
├── go.sum
├── README.md
├── NetWeave_Independent_Architecture_Audit.pdf   # preserved, gitignored
├── docs/
│   ├── DEPENDENCY_MATRIX.md
│   ├── DEVELOPMENT_SETUP.md
│   ├── ENVIRONMENT_AUDIT.md
│   ├── PHASE_0B_FEASIBILITY_PLAN.md
│   ├── PHASE_0_REPORT.md
│   ├── PLATFORM_COMPATIBILITY.md
│   ├── WORKSPACE_CLEANUP_REPORT.md
│   ├── command-center/     # 7 historical docs (EXP05 retired)
│   └── ui-audit/           # 7 historical audit docs
├── experiments/
│   └── p01_interface_identification/   # preserved & verified (8 files)
│       (+ 2 locked rolldown .node stub files pending release — see §6)
└── [empty] cmd/ internal/ desktop/ browser-extension/ contracts/
            tests/ benchmarks/ scripts/ configs/ packaging/
```

## 9. Git Status Note
Working tree currently holds unstaged deletions (`D experiments/exp01..05/...`) and updated `go.mod`/`go.sum`/cleanup docs relative to the local snapshot tag `archive/exp01-05-retired`. Run `git add -A && git commit -m "chore: retire EXP01-EXP05 after validation"` whenever you want to record the clean state on `main` (left uncommitted pending your review).

## 10. Final Verdict & Post-Cleanup Update

**`EXPERIMENTAL UI RETIRED — WORKSPACE CLEAN — READY FOR CONTINUED NETWORKING FEASIBILITY TESTING`**

*Post-cleanup update (December 28, 2026):* The 2 previously locked `rolldown-binding.win32-x64-msvc.node` stubs were confirmed unlocked and removed cleanly along with the empty leftover `experiments/exp04_wails_svelte_echarts/` and `experiments/exp05_command_center/` directories (`~52.6 MiB` recovered). A clean orphan production baseline branch (`main`) replaces the retired `EXP01`–`EXP05` commit ancestry while keeping `archive/exp01-05-retired` strictly local.
