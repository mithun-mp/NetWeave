# NetWeave Orchestration — Platform Compatibility Matrix

NetWeave targets **native Linux (particularly Kali Linux)** and **Microsoft Windows**. This matrix documents verified OS-level differences and constraints that future architecture phases must respect.

## 1. Desktop & Build Stack

| Area | Windows 11 (26H2, Verified) | Linux / Kali Linux (Documented — Not Yet Tested) |
|---|---|---|
| Wails v3 runtime | WebView2 Evergreen (`159.0.4402.78` installed) | GTK4 + WebKitGTK 6.0 (default on Debian 13+ / newer Kali); `-tags gtk3` + WebKit2GTK 4.1 fallback on Debian 12 bases |
| Linux packages needed | N/A | `build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev` (or `libgtk-3-dev libwebkit2gtk-4.1-dev` for `-tags gtk3`) |
| Wails v3 CGO requirement | Built cleanly with **`CGO_ENABLED=0`** (`12.4 MB`) and **`CGO_ENABLED=1`** (`19.9 MB`) | Typically requires CGO for GTK/WebKitGTK bindings |
| `go test -race` | Requires MinGW-w64 GCC (`16.2.0` installed) | Requires `gcc` / `build-essential` |
| SQLite (`modernc.org/sqlite`) | Verified pure Go (`CGO_ENABLED=0`) | Supported pure Go (`CGO_ENABLED=0`) |
| Frontend tooling | Node `24.18.0`, npm `11.16.0`, Vite `8.4.5`, Svelte `5.63.0` | Same Node/npm/Vite/Svelte requirements |

## 2. Networking & Transport Stack

| Capability | Windows 11 | Linux / Kali Linux |
|---|---|---|
| Host routing model | **Strong host model** by default | **Weak host model** by default (`rp_filter` = `max(conf.all, conf.<dev>)`) |
| Per-socket interface binding | `IP_UNICAST_IF` (**network byte order** `IF_INDEX`) / `IPV6_UNICAST_IF` (**host byte order**) | `SO_BINDTODEVICE` (unprivileged on unbound sockets since Linux 5.7) |
| Native MPTCP socket API | **Not natively available** in Winsock | `IPPROTO_MPTCP` (`262`) on Linux `≥ 5.6`; userspace PM (`mptcp_pm`) on `≥ 5.19` |
| Policy / per-app routing | WFP `FwpmConnectionPolicyAdd0` (requires `routepolicies=enabled` + Administrator) | `ip rule` / `ip route` + `fwmark` / `cgroup` eBPF + `src_valid_mark=1` |
| Local IPC | Named pipes (require `PIPE_REJECT_REMOTE_CLIENTS` + explicit DACL + SQOS) | Unix domain sockets (`0700` dir, `0600` socket, `SO_PEERCRED`) |
| Packet capture CLI | `tshark` / Wireshark (with Npcap) — **no native `tcpdump`** | `tcpdump`, `tshark`, Wireshark |
| Privileged capability model | Windows Service / UAC elevated helper | `CAP_NET_ADMIN` (plus `CAP_BPF` only if loading BPF `struct_ops`) |
| Browser Native Messaging | Registry key pointing to JSON host manifest | Manifest JSON under Chrome/Chromium `NativeMessagingHosts/` dir |

## 3. WSL2 Limitation
WSL2 (including mirrored networking mode) is **not** a substitute for native Windows multi-interface orchestration or native Linux testing. Real Linux/MPTCP/Netlink/Kali validation must be performed on native Linux (or a dedicated VM/physical host with multiple real uplinks).

## 4. Current Windows Host Constraints
1. Only **1 active external uplink** (`Wi-Fi`) is present; `Ethernet` is disconnected and `Npcap Loopback Adapter` is virtual. Multi-interface transmission experiments cannot run on this hardware until a second physical uplink is connected.
2. Wireshark / `tshark` `5.0.1` is installed under `C:\Program Files\Wireshark\` (Npcap `Running`; USBPcap not installed).
3. `git`, Go toolchain, Wails v3 (incl. user-confirmed manual UI and `wails3 dev` hot reload), GCC, `iperf3`, and Wireshark/`tshark` are verified natively on Windows 11 26H2 (`WINDOWS DEVELOPMENT ENVIRONMENT READY`). **Linux / Kali Linux compatibility listed in §§1–2 is documented from official specs only and remains unverified until executed on native Linux.**
4. Multi-interface socket steering mechanisms for Windows are planned (not yet executed) in `docs/PHASE_0B_FEASIBILITY_PLAN.md`.
