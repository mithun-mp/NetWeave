# NetWeave Orchestration — Environment Audit

**Audit Date:** December 23, 2026<br>
**Workspace:** `<PROJECT_ROOT>`

## 1. Host System Specification

| Property | Value |
|---|---|
| Operating System | Microsoft Windows 11 Home Single Language (GA release) |
| Version / Build | `26H2` (`Build 26300.10251`, released Sep 29, 2026) |
| Registry Note | `ProductName` reports `"Windows 10 Home Single Language"` (standard Windows 11 legacy compatibility string); `DisplayVersion` is `26H2` |
| Release Channel | General Availability (WindowsSelfHost `BranchName`/`Ring` empty — not an Insider flight) |
| Architecture | `amd64` (64-bit) |
| CPU | Multi-core x86_64 laptop CPU (10 cores / 16 logical processors) |
| GPU | Dedicated laptop GPU (not required by NetWeave) |
| Memory | 15.71 GB total (~4.66 GB free at audit start) |
| Disk `C:` (Before → After) | 63.07 GB free → 58.13 GB free (Total 340.20 GB; ~4.94 GB net consumed) |
| Shell | Windows PowerShell `5.1.26100.10248` |
| Package Manager | `winget v1.30.320` (healthy; no `choco`/`scoop`) |
| WSL | Installed, default version 2 (not used for native Windows builds) |

### Windows 11 26H2 Compatibility Notes
- Build `26300` is the GA release of Windows 11 26H2 (sharing its servicing platform with 24H2/25H2).
- No Insider-preview instability risk applies, though future kernel/Winsock/WFP updates should still be regression-tested against policy-routing behavior.

## 2. Before-and-After Environment Summary

| Component | Before Phase 0 | After Phase 0 | Executable Path | Status |
|---|---|---|---|---|
| Go | Not installed | `go1.27.5 windows/amd64` | `C:\Program Files\Go\bin\go.exe` | Installed & Verified |
| GCC (MinGW-w64 UCRT) | Not installed | `16.2.0` (`x86_64-w64-mingw32`, r3) | `...\WinLibs.POSIX.UCRT...\mingw64\bin\gcc.exe` | Installed & Verified |
| Wails CLI | Not installed | `v3.0.0` (stable) | `<USER_HOME>\go\bin\wails3.exe` | Installed & Verified |
| `gopls` | Not installed | `v0.25.0` | `<USER_HOME>\go\bin\gopls.exe` | Installed & Verified |
| Delve (`dlv`) | Not installed | `1.28.0` | `<USER_HOME>\go\bin\dlv.exe` | Installed & Verified |
| `govulncheck` | Not installed | `v1.1.4` (DB updated `2026-12-16`) | `<USER_HOME>\go\bin\govulncheck.exe` | Installed & Verified |
| `iperf3` | Not installed | `3.22.2` (Cygwin x86_64) | `...\ar51an.iPerf3...\iperf3.exe` | Installed & Verified |
| Wireshark / `tshark` | Not installed | `5.0.1` (`v5.0.1-0-ga9589dc5ca5d`) | `C:\Program Files\Wireshark\{Wireshark,tshark}.exe` | Installed & Verified |
| Node.js | `v24.18.0` (Maint. LTS) | `v24.18.0` (preserved) | `C:\Program Files\nodejs\node.exe` | Compatible |
| npm | `11.16.0` | `11.16.0` (preserved) | `C:\Program Files\nodejs\npm.ps1` | Compatible |
| Git | `2.55.0.windows.3` | `2.55.0.windows.3` (preserved) | `C:\Program Files\Git\cmd\git.exe` | Compatible |
| WebView2 Runtime | `159.0.4402.78` | `159.0.4402.78` (preserved) | System Evergreen | Compatible |
| Npcap Service | Running | Running (preserved untouched) | `C:\Program Files\Npcap` | Compatible |
| USBPcap | Not installed | Not installed (omitted) | — | Intentional |
| VC++ Redist x64 | `14.51.36247.0` | `14.52.37029.0` (upgraded `/norestart`) | System (`Microsoft.VCRedist.2015+.x64`) | Upgraded & Verified |
| VS Code | Not in standard paths | Not found (`code` absent) | Only `~/.vscode/extensions/google.google-antigravity-1.6.0` present | Not installed |
| Visual Studio 2022 | Empty directory | Empty directory (unchanged) | `C:\Program Files (x86)\Microsoft Visual Studio\2022` | No MSVC `cl.exe` |
| `tcpdump` | Not installed | N/A on Windows | — | Linux-only |
| GTK4 / WebKitGTK 6.0 | N/A | N/A on Windows | — | Linux-only |

### PATH Conflict Verification
- Single `go.exe`, single `gcc.exe`, and single `iperf3.exe` resolved on `PATH`.
- `<USER_HOME>\go\bin` was added to user `PATH` by the official Go MSI installer (no manual duplicate entry added).
- Note: Existing user `PATH` already contained unrelated Python/Docker/MiKTeX entries (including a pre-existing duplicate MiKTeX entry); none were modified.

## 3. Read-Only Network Interface Observations

Observed on December 23, 2026 (no adapters, routes, DNS, or firewalls modified; **all assigned IPv4 addresses sanitized to RFC 5737 / representative RFC 3927 documentation values**, hardware model names generalized):

| Interface | `ifIndex` | State | Assigned IP(s) (Sanitized) | Negotiated Link Speed | Default Route? | Role |
|---|---|---|---|---|---|---|
| `Wi-Fi` (physical 802.11 adapter) | `9` | Up / Connected | `192.0.2.10/24` (doc example) | `72.2 Mbps` | Yes (`192.0.2.1`) | **Sole active external connection** |
| `Ethernet` (physical GbE adapter) | `15` | Disconnected | `169.254.1.10/16` (APIPA example) | `0 bps` | No | Not an available path |
| `Npcap Loopback Adapter` | `4` | Up / Connected | `169.254.1.20/16` (APIPA example), `fe80::...` | `1.2 Gbps` (virtual) | No | Virtual loopback — **not** an internet path |
| `Local Area Connection* 1` | `11` | Disconnected | `169.254.1.30/16` (APIPA example) | — | No | Virtual Wi-Fi Direct |
| `Local Area Connection* 2` | `18` | Disconnected | `169.254.1.40/16` (APIPA example) | — | No | Virtual Wi-Fi Direct |
| `Bluetooth Network Connection` | `16` | Disconnected | `169.254.1.50/16` (APIPA example) | — | No | Not an available path |
| `Loopback Pseudo-Interface 1` | `1` | Up / Loopback | `127.0.0.1/8`, `::1/128` | — | No | OS loopback |

### Crucial Terminology Distinctions for NetWeave
Future NetWeave code must **not** equate any two of these properties:
1. **Detected interface:** Present in OS enumeration (`net.Interfaces()`). Example: `Ethernet`, `Bluetooth`.
2. **Operational interface:** Administrative + link state is `UP`/`RUNNING`. Example: `Wi-Fi`, `Npcap Loopback Adapter`.
3. **Assigned IP address:** Has an IP bound (APIPA `169.254.x.x` and loopback `127.0.0.1` do **not** imply external connectivity).
4. **Destination reachability:** Confirmed L3/L4/L7 path to a *specific* remote destination (not just a default gateway).
5. **Negotiated link speed:** PHY/driver radio or NIC rate (e.g., `72.2 Mbps` on `Wi-Fi`, `1.2 Gbps` virtual on Npcap Loopback) — **not** end-to-end internet speed.
6. **Measured throughput:** Actual observed goodput achieved over time to a destination (affected by Wi-Fi contention, upstream ISP caps, and congestion).
7. **Usable network path:** An operational `(local endpoint, remote endpoint, protocol)` tuple verified reachable, policy-permitted, and non-virtual.

Currently, this machine has **1** operational external network interface (`Wi-Fi`). Multi-interface transmission experiments (`P02`–`P04`) require a second active physical uplink (e.g., Ethernet cable or USB tethering) and are planned in `docs/PHASE_0B_FEASIBILITY_PLAN.md`.

*Note:* Historical LAN IPs, hardware model names, and personal user paths in this document have been sanitized for the clean production baseline. Raw pre-sanitization evidence is preserved strictly in the local backup archive.

## 4. Phase 0A Closure Status

Phase 0A is closed with verdict **`WINDOWS DEVELOPMENT ENVIRONMENT READY`** (including user-observed PASS on all `exp04` desktop UI, ECharts, and `wails3 dev` hot-reload checks). Native Linux / Kali Linux compatibility and production implementation readiness remain **unverified**.
