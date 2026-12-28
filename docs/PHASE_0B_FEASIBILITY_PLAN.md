# NetWeave Orchestration — Phase 0B Networking Feasibility Plan

**Status:** `P01` **PASS** (executed Dec 23, 2026) — `P02`–`P04` **Not Yet Authorized**<br>
**Prepared:** December 23, 2026<br>
**Target OS for Phase 0B:** Microsoft Windows 11 Home 26H2 (`Build 26300.10251`, `amd64`)<br>
**Prerequisite Baseline:** `WINDOWS DEVELOPMENT ENVIRONMENT READY` (Phase 0A closed)

> **Execution boundary:** Only isolated experiment `P01` (`experiments/p01_interface_identification/`) and read-only non-admin Npcap privilege verification have been executed. `P02`–`P04` remain unimplemented and unauthorized. No production NetWeave modules, routes, DNS rules, firewall rules, interface metrics, registry keys, or system-wide MPTCP settings were modified.

---

## 1. Verified Technical Facts vs Proposed Mechanisms vs Assumptions

### 1.1 Verified Official Facts (Go & Microsoft Documentation)
1. **Go `net.Interfaces()` / `net.Interface`:** Returns OS-level interface `Index`, `Name`, `MTU`, `HardwareAddr`, `Flags` (`FlagUp`, `FlagRunning`, `FlagLoopback`, `FlagBroadcast`, `FlagMulticast`), and assigned unicast addresses via `iface.Addrs()`. It does **not** report interface type (`Ethernet` vs `Wi-Fi` vs `USB tether`), `NET_LUID`, route metrics, default gateway, or `WeakHostSend` state.
2. **Go `net.Dialer.LocalAddr`, `Control`, `ControlContext`, and `syscall.RawConn`:**
   - `ControlContext(ctx, network, address, c syscall.RawConn) error` runs **after** the OS socket is created and **before** `bind()`/`connect()`.
   - When dialing `"tcp"`, Go may open `"tcp4"` or `"tcp6"` sockets (dual-stack / Happy Eyeballs), so `ControlContext` receives `"tcp4"` or `"tcp6"` (not `"tcp"`).
   - `c.Control(func(fd uintptr))` provides safe access to the raw Windows socket handle (`windows.Handle(fd)`).
3. **Windows IP Helper API (`iphlpapi.dll`):**
   - `GetAdaptersAddresses` returns linked `IP_ADAPTER_ADDRESSES` structures containing `IfIndex`, `Luid` (`NET_LUID`), `IfType` (IANA type, e.g., `IF_TYPE_ETHERNET_CSMACD`, `IF_TYPE_IEEE80211`), `OperStatus` (`IfOperStatusUp`, etc.), `Ipv4Metric`, `Ipv6Metric`, unicast addresses, and gateway/DNS metadata.
   - `GetBestRoute2` resolves the best `MIB_IPFORWARD_ROW2` route and `BestSourceAddress` given optional `InterfaceLuid`, `InterfaceIndex`, `SourceAddress`, and mandatory `DestinationAddress`.
   - `GetIfEntry2` populates `MIB_IF_ROW2`, including `InOctets` and `OutOctets` (`ULONG64`), `OperStatus`, and `TransmitLinkSpeed`/`ReceiveLinkSpeed`.
   - `NotifyIpInterfaceChange` delivers asynchronous interface state-change callbacks; **`CancelMibChangeNotify2` must never be called inside its own callback thread** (causes deadlock).
4. **Windows `golang.org/x/sys/windows` Coverage:**
   - Exports `GetAdaptersAddresses`, `SetsockoptInt`, `NotifyIpInterfaceChange`, `NotifyRouteChange2`, and `NotifyUnicastIpAddressChange`.
   - Does **not** export `GetBestRoute2`, `GetIfEntry2`, `IP_UNICAST_IF`, or `IPV6_UNICAST_IF` directly; call `GetBestRoute2`/`GetIfEntry2` via `windows.NewLazyDLL("iphlpapi.dll")` and define Winsock2 constants from `ws2ipdef.h` explicitly (`IPPROTO_IP = 0`, `IPPROTO_IPV6 = 41`, `IP_UNICAST_IF = 31`, `IPV6_UNICAST_IF = 31`).
5. **Windows Host Model & Winsock Interface Selection:**
   - Windows Vista–11 enforce the **Strong Host Model** by default (`WeakHostSend = FALSE`, `WeakHostReceive = FALSE`). Under Strong Host, `bind()` to a local IP restricts outbound route selection to the interface owning that IP.
   - **Critical distinction:** `bind()` (`LocalAddr`) alone is **not** a universal guarantee if `WeakHostSend` is enabled on an interface (e.g., certain VPN/virtual setups) or on weak-host OSes (like Linux).
   - `IP_UNICAST_IF` (IPv4) takes a `DWORD` interface index in **network byte order (big-endian)** — on `amd64` little-endian Windows, byte-swap `ifIndex` (e.g., `htonl`). Values in `0.x.x.x` (except `0.0.0.0`) are interpreted as interface indexes.
   - `IPV6_UNICAST_IF` (IPv6) takes a `DWORD` interface index in **host byte order (little-endian on `amd64`)**.
   - Both options are documented by Microsoft for `IPPROTO_IP`/`IPPROTO_IPV6` sockets including `SOCK_STREAM` (TCP), and setting value `0` resets the override back to default routing.
6. **Privileges:** `GetAdaptersAddresses`, `GetBestRoute2`, `GetIfEntry2`, `NotifyIpInterfaceChange`, `LocalAddr`, and `IP_UNICAST_IF`/`IPV6_UNICAST_IF` are standard **unprivileged** user-mode calls. Packet capture via Npcap/`tshark` may require elevation depending on Npcap's install configuration (Admin-only vs all users).

### 1.2 Proposed Mechanisms (To Be Tested in Phase 0B)
- Use `GetAdaptersAddresses` + `GetBestRoute2` + `GetIfEntry2` as the authoritative Windows path/interface inspection layer (paired with `net.Interfaces()` cross-check).
- For explicit interface-bound TCP egress in Go (`P03`), test **both** strategies separately and combined:
  1. `LocalAddr` only (source IP binding)
  2. `ControlContext` + `IP_UNICAST_IF` / `IPV6_UNICAST_IF` only (explicit interface index, letting OS pick source IP)
  3. `LocalAddr` + `IP_UNICAST_IF` / `IPV6_UNICAST_IF` combined (explicit interface index + matching source IP)
- Verify actual physical egress via **three independent signals** (`P04`): socket `conn.LocalAddr()`, per-interface `GetIfEntry2` `OutOctets`/`InOctets` deltas, and controlled `tshark` capture filtered strictly to our test endpoint IP/port.

### 1.3 Assumptions & Unverified Points (Flagged Explicitly)
- **Assumption:** On Windows 11 26H2, `IP_UNICAST_IF` and `IPV6_UNICAST_IF` work without error on TCP `SOCK_STREAM` sockets created inside Go's `net.Dialer.ControlContext` (must be empirically proven in `P03`).
- **Assumption:** Calling `IP_UNICAST_IF` with a mismatched `LocalAddr` (IP from Interface A, `ifIndex` from Interface B) returns an error or drops packets rather than leaking across interfaces (negative test in `P03`).
- **Assumption:** A second physical uplink (USB phone tethering or wired Ethernet) will be physically attached by the developer during `P02`–`P04`.
- **Unverified:** Behavior when both uplinks share the same upstream router/subnet (overlapping RFC 1918 prefix) or same ISP gateway.
- **Unverified:** Whether Npcap on this machine permits non-elevated `tshark` capture (must check before running `P04`; do not reinstall Npcap).
- **Unverified:** Native Linux / Kali Linux equivalents (`SO_BINDTODEVICE`, weak host, `rp_filter`, `ip rule`) — **out of scope** for Windows Phase 0B.

---

## 2. Proposed Controlled Test Endpoint (No External Server Assumed)

Phase 0B must **not** assume access to an unprovided external server or hit arbitrary public sites with synthetic probes.

**Proposed endpoint:** A tiny, disposable Go HTTP/TCP echo+telemetry server (`experiments/p00_echo_server`, ~60 lines, **not yet created**) that we control completely:
- Listens on a chosen TCP port (e.g., `18080`, ephemeral/non-privileged) over IPv4 (and optionally IPv6 where available).
- Exposes `GET /whoami` returning JSON:
  ```json
  { "remoteAddr": "<observed client IP:port>", "serverAddr": "<local IP:port>", "timestamp": "<RFC3339>", "reqId": "<id>" }
  ```
- Exposes `POST /sink` (reads & discards a fixed small payload, e.g., `256 KiB`–`1 MiB`, returning byte count received — strictly bounded, **no uncontrolled bandwidth test**).
- **Where to run it (two tiers):**
  1. **LAN / Dual-Subnet Lab (preferred initial validation):** A second device on a reachable subnet, **or** a user-supplied phone/laptop/VM reachable via **both** Interface A (e.g., Wi-Fi) and Interface B (e.g., Ethernet or USB tether). *Note:* If testing against a single LAN device reachable on only one subnet, Interface B won't have a route — both interfaces must be able to reach the test endpoint!
  2. **Two-ISP / Internet Endpoint (optional follow-up):** A user-owned/authorized VPS or cloud VM exposing only port `18080` (with basic shared token header or IP allowlist + immediate teardown after the test) so each interface observes a distinct public source IP at `/whoami`.
- **Firewall note:** Running the echo server on a separate Windows/Linux host may require a temporary user-approved inbound rule for TCP `18080` on that *test server* only. Do **not** modify firewall rules on the NetWeave dev host automatically.

---

## 3. Detailed Experiment Specifications (`P01`–`P04`)

### P01 — Native Network Interface Identification and Classification

| Field | Specification |
|---|---|
| **Objective** | Enumerate all Windows network interfaces with rich OS metadata and classify each accurately as `physical-up`, `physical-down`, `virtual-loopback`, `virtual-other`, or `usable-candidate` (without claiming destination reachability yet). |
| **Technical Mechanism** | Cross-reference Go `net.Interfaces()` with Windows `GetAdaptersAddresses` (`IfType`, `OperStatus`, `Ipv4Metric`, `Ipv6Metric`, `Luid`, gateway presence, DNS servers), `GetIfEntry2` (link speeds, octet counters), and `GetBestRoute2` (read-only route lookup to a caller-supplied IP). Optionally register `NotifyIpInterfaceChange` for a short window (e.g., 10 s) and deregister outside callback via `CancelMibChangeNotify2`. |
| **Required Hardware** | Current Windows 11 host only (single `Wi-Fi` uplink is sufficient; **no second uplink required**). |
| **Required Software** | Go `1.27.5`, existing `golang.org/x/sys` (`v0.49.0` already in `go.mod`/`go.sum` — **no new dependency needed**). |
| **Network Topology** | Local host read-only inspection only. Zero packets transmitted. |
| **Inputs / Outputs** | **Input:** Optional `--dest <ip>` flag for read-only `GetBestRoute2`. **Output:** Structured table + JSON report per interface (`ifIndex`, `LUID`, `Name`, `Description`, `IfType`, `OperStatus`, `Ipv4Metric`, `Ipv6Metric`, `MTU`, `MAC`, `IPs` with APIPA/loopback tags, `Gateways`, `Classification`, `OutOctets`, `InOctets`). |
| **Proposed Go Packages** | `net`, `encoding/json`, `flag`, `unsafe`, `golang.org/x/sys/windows` (+ `NewLazyDLL("iphlpapi.dll")` for `GetBestRoute2`/`GetIfEntry2`). |
| **Required Privileges** | **Unprivileged** standard user. |
| **Implementation Approach** | Separate OS syscall wrapper (`adapters_windows.go`) from classification logic (`classify.go`) so unit tests run purely on mock structs without touching hardware. Use safe buffer-growth loop handling `ERROR_BUFFER_OVERFLOW` in `GetAdaptersAddresses`. |
| **Expected Behavior** | `Wi-Fi` (`ifIndex 9`) classified as operational physical IPv4 candidate with default gateway; `Ethernet` (`ifIndex 15`) classified as physical-down (APIPA `169.254.x.x`); `Npcap Loopback Adapter` (`ifIndex 4`) classified as `virtual-loopback` (excluded from external path candidates). |
| **Failure Scenarios** | `ERROR_BUFFER_OVERFLOW` on resize race (retry loop); zero-length MAC / missing gateway on virtual adapters; IPv6-only interface with no IPv4 gateway; deadlock if `CancelMibChangeNotify2` called inside callback. |
| **Safety Considerations** | 100% read-only; zero socket sends; zero config writes; clean `CancelMibChangeNotify2` before exit. |
| **Exact Acceptance Criteria** | 1. Matches `Get-NetAdapter` + `netsh interface ipv4 show interfaces` on `ifIndex`, `OperStatus`, `MTU`, and IPs. 2. Correctly excludes `Loopback Pseudo-Interface 1`, `Npcap Loopback Adapter`, and all APIPA-only/disconnected adapters from `usable-candidate`. 3. Reports `Ipv4Metric`, `Ipv6Metric`, `LUID`, and `IfType` without panics or leaks. 4. Passes `go vet` and `go test -race`. |
| **Verification Method** | Side-by-side comparison against `Get-NetAdapter`, `Get-NetIPInterface`, and `Get-NetRoute` (read-only). |
| **Cleanup Procedure** | Cancel notification handle via `CancelMibChangeNotify2`; close nothing persistent; no files left outside temp/output JSON. |
| **Known Platform Limitations** | Does not detect **shared upstream fate** (e.g., USB tether using the same Wi-Fi upstream), captive portals, or ISP reachability. Linux equivalent requires `netlink`/`rtnetlink`. |

---

### P02 — Simultaneous Connectivity Through Two Physical Network Interfaces

| Field | Specification |
|---|---|
| **Objective** | Confirm that two distinct physical uplinks (e.g., `Wi-Fi` + `Ethernet` or `Wi-Fi` + USB smartphone tethering) can remain simultaneously operational, hold valid routable IPs/gateways, and independently reach the controlled test endpoint **without** disabling either interface or altering system routes/metrics. |
| **Technical Mechanism** | Read-only `P01` snapshot + independent per-interface ICMP/TCP reachability check using `GetBestRoute2(ifIndex, dest)` and concurrent TCP connects (via `LocalAddr` matching each interface's IP) to the controlled echo endpoint's `GET /whoami`. Record each interface's observed `remoteAddr`, TCP handshake RTT, and whether the two uplinks share the same gateway/public egress IP (shared-fate check). |
| **Required Hardware** | Windows 11 host + **second active physical uplink** (e.g., wired Ethernet to a separate router/subnet, or Android/iOS USB tethering over cellular data — **recommended** so the two paths are truly independent). |
| **Required Software** | Go `1.27.5`, `P01` classifier, controlled echo endpoint (`p00_echo_server`). |
| **Network Topology** | Host `[IF-A: Wi-Fi, IF-B: USB Tether/Ethernet]` → two independent access networks → Controlled Echo Server (`TCP 18080`). *(Note: if both IF-A and IF-B only reach the same local LAN, explicitly flag shared upstream fate.)* |
| **Inputs / Outputs** | **Input:** Echo server URL/IP:port, selected `ifIndex` pair (`IF-A`, `IF-B`), optional auth token. **Output:** Timestamped JSON showing simultaneous `UP` state, `GetBestRoute2` result per interface, concurrent TCP connect success/failure, RTT, and server-observed `remoteAddr` for each connection. |
| **Proposed Go Packages** | `net`, `net/http`, `context`, `sync`, `time`, `encoding/json`, `golang.org/x/sys/windows`. |
| **Required Privileges** | **Unprivileged** standard user. |
| **Implementation Approach** | Run `GET /whoami` concurrently (one goroutine per interface, `sync.WaitGroup`, `context.WithTimeout`) against the controlled endpoint; keep both connections open concurrently for e.g. 5 s to verify neither tears down the other. |
| **Expected Behavior** | Windows keeps both interfaces `IfOperStatusUp` simultaneously; both concurrent TCP connections succeed and remain established; if uplinks are different ISPs/NATs, `/whoami` reports **two distinct** client source IPs. |
| **Failure Scenarios** | OS/Wi-Fi Sense drops Wi-Fi when Ethernet connects (power/group policy); overlapping IPv4 subnet (both `192.168.1.0/24`) causing ambiguous ARP/next-hop; USB tether disabled/screen-locked; endpoint unreachable from one uplink (firewall/CGNAT). |
| **Safety Considerations** | Strict timeouts (`5s`), tiny HTTP GET payloads (`< 1 KB`), **zero** route/metric/adapter changes, **zero** bulk traffic, **no** external third-party target flooding. |
| **Exact Acceptance Criteria** | 1. Both interfaces report `IfOperStatusUp` before, during, and after the test. 2. Both concurrent TCP connections to the controlled endpoint succeed and stay open simultaneously. 3. Echo server logs both concurrent connections arriving with distinct expected source identities (or documented shared-NAT IP if LAN-only). 4. Default route table (`Get-NetRoute 0.0.0.0/0`) is identical before and after the run. |
| **Verification Method** | Echo server access logs + `Get-NetRoute` before/after diff + `GetIfEntry2` interface status check. |
| **Cleanup Procedure** | Close both HTTP/TCP connections cleanly; stop echo server when done. No OS state modified. |
| **Known Platform Limitations** | Windows may assign lower default metric to Ethernet over Wi-Fi (normal — does not prevent explicit binding). Some corporate/hotel Wi-Fi or Windows Wi-Fi policies disconnect Wi-Fi upon Ethernet link-up; user must note if that occurs (do **not** silently alter policy). |

---

### P03 — Explicit Interface-Bound TCP Connections on Native Windows Using Go

| Field | Specification |
|---|---|
| **Objective** | Empirically test and compare all three Go TCP binding strategies on Windows 11 26H2 (`amd64`) for **both IPv4 (`tcp4`) and IPv6 (`tcp6`, if available)**: (A) `LocalAddr` only, (B) `IP_UNICAST_IF`/`IPV6_UNICAST_IF` only, (C) `LocalAddr` + `IP_UNICAST_IF`/`IPV6_UNICAST_IF` combined — plus negative mismatch tests. |
| **Technical Mechanism** | Use `net.Dialer.ControlContext` to intercept the raw `windows.Handle(fd)` before `connect()`/`bind()`. Branch explicitly on `network` (`"tcp4"` vs `"tcp6"`). Apply `windows.SetsockoptInt(fd, IPPROTO_IP, IP_UNICAST_IF, htonl(ifIndex))` for IPv4 (**network byte order!**) and `windows.SetsockoptInt(fd, IPPROTO_IPV6, IPV6_UNICAST_IF, int(ifIndex))` for IPv6 (**host byte order!**). Also run two **negative control tests**: (N1) wrong byte order on IPv4 (confirms failure/rejection when `ifIndex` is not byte-swapped), and (N2) mismatched `LocalAddr` (IP from `IF-A`) + `IP_UNICAST_IF` (`IF-B`) to verify Strong Host enforcement. |
| **Required Hardware** | Same two-uplink setup as `P02` (IPv6 tests skipped and logged `NOT TESTED` if either uplink lacks routable IPv6). |
| **Required Software** | Go `1.27.5`, `golang.org/x/sys/windows`, controlled echo endpoint (`p00_echo_server`). |
| **Network Topology** | Same as `P02`, with controlled `POST /sink` (`256 KiB` bounded payload per trial) and `GET /whoami`. |
| **Inputs / Outputs** | **Input:** Mode (`localaddr`, `unicast_if`, `both`, `mismatch_neg`, `bad_byteorder_neg`), `ifIndex`, optional `localIP`, endpoint address, payload size (`256 KiB` default, capped at `1 MiB`). **Output:** Per-trial JSON: `mode`, `family`, `ifIndex`, `setsockoptErr`, `dialErr`, `localAddrUsed`, `serverObservedRemoteAddr`, `bytesSent`, `durationMs`. |
| **Proposed Go Packages** | `net`, `context`, `encoding/binary`, `syscall`, `io`, `bytes`, `golang.org/x/sys/windows`. |
| **Required Privileges** | **Unprivileged** standard user. |
| **Implementation Approach** | Small helper `htonl(v uint32) int` (using `binary.BigEndian` on a 4-byte buffer read as native `uint32`, or explicit bit-shift for clarity) strictly isolated to IPv4. Use explicit `"tcp4"`/`"tcp6"` dial networks (avoid ambiguous `"tcp"` Happy Eyeballs in controlled experiments). |
| **Expected Behavior** | Mode A works under default Windows Strong Host. Mode B forces egress via `ifIndex` and lets Windows select that interface's matching source IP (even when `ifIndex` is the *non-default*, higher-metric interface!). Mode C succeeds with both matching. Negative test N2 fails cleanly (expected under Strong Host) rather than silently leaking via the wrong interface. |
| **Failure Scenarios** | `WSAEINVAL` (`10022`) or `WSAEADDRNOTAVAIL` (`10049`) if byte order is wrong or interface lacks route/IP for that address family; `connect()` timeout if the non-default interface has no upstream route to the destination; DNS resolution leaking out the default interface if a hostname (not raw IP) is passed! *(Pass pre-resolved literal IPs in `P03` to isolate socket binding from DNS.)* |
| **Safety Considerations** | Bound payload (`≤ 1 MiB`), strict timeouts (`5s`), zero route/firewall/metric/registry edits, zero third-party targets. |
| **Exact Acceptance Criteria** | 1. Mode B (`IP_UNICAST_IF` with `htonl`) successfully connects and sends `256 KiB` through the **non-default** (higher-metric) interface without setting `LocalAddr`. 2. Mode C succeeds on both `IF-A` and `IF-B`. 3. Negative test N2 (mismatched IP + `ifIndex`) does **not** silently send via the unintended interface (error recorded and explained). 4. Negative test N1 (wrong IPv4 byte order) behavior is documented empirically. 5. IPv6 `IPV6_UNICAST_IF` (host byte order) passes if IPv6 is available on both uplinks, else explicitly recorded `NOT TESTED — no IPv6 uplink`. |
| **Verification Method** | Cross-verified immediately by `P04` (never trust `LocalAddr()` alone!). |
| **Cleanup Procedure** | Close sockets; exit process (per-socket options vanish automatically when sockets close). |
| **Known Platform Limitations** | Does **not** bind DNS queries (separate OS resolver). Does **not** apply to unmodified third-party applications (requires WFP or proxy in later phases). Not compatible with Linux `SO_BINDTODEVICE` code path (separate OS file required). |

---

### P04 — Independent Verification of Actual Packet Egress

| Field | Specification |
|---|---|
| **Objective** | Independently prove which **physical network interface** actually transmitted and received packets during `P03`, using **three orthogonal evidence sources**: (1) socket `LocalAddr()` + server `remoteAddr`, (2) per-interface OS octet counters (`GetIfEntry2`), and (3) controlled `tshark` packet capture strictly filtered to our test endpoint. |
| **Technical Mechanism** | Wrap each `P03` trial (`256 KiB` bounded `POST /sink` to the controlled endpoint, run sequentially per interface with a quiet 2 s settle gap):<br>• **Signal 1 (Socket/Peer):** Record `conn.LocalAddr()` and echo server's observed `remoteAddr`.<br>• **Signal 2 (OS Counters):** Snapshot `GetIfEntry2` `OutOctets`/`InOctets` for **both** `IF-A` and `IF-B` immediately before and after the transfer; confirm `ΔOutOctets` matches `~256 KiB + TCP/IP overhead` on the **target** interface and stays near baseline noise on the other.<br>• **Signal 3 (Wire Proof):** Run `tshark` simultaneously on `IF-A` and `IF-B` (using exact NPF device IDs from `tshark -D`) with a **strict capture filter**: `host <echo-server-ip> and tcp port 18080` (zero unrelated traffic captured!), writing to temporary `.pcapng` files (gitignored) and summarizing packet counts / byte totals / src MAC / src IP per interface. |
| **Required Hardware** | Same two-uplink setup as `P02`–`P03`. |
| **Required Software** | Go `1.27.5`, `P03` binary, `C:\Program Files\Wireshark\tshark.exe` (`5.0.1`), existing Npcap service (`Running`), controlled echo endpoint. |
| **Network Topology** | Identical to `P03` — strictly bounded to our controlled endpoint IP & port `18080`. |
| **Inputs / Outputs** | **Input:** Target `ifIndex` (`IF-A` or `IF-B`), NPF capture IDs, echo server literal IP & port (`18080`), payload (`256 KiB`), capture duration cap (`15s`). **Output:** Verification report comparing all 3 signals side by side (`PASS` only when **all three agree** on the target interface). |
| **Proposed Go Packages** | `os/exec` (invoking `tshark.exe` with strict filter args, **no shell interpolation**), `context`, `encoding/json`, `golang.org/x/sys/windows` (`GetIfEntry2`). |
| **Required Privileges** | **Check first:** Test whether existing Npcap allows non-elevated `tshark` capture. If Npcap is configured Admin-only, request **explicit user approval** for a single elevated run of `tshark` (do **not** reinstall Npcap or create persistent privileged services). |
| **Implementation Approach** | Run `IF-A` trial alone first, then `IF-B` trial alone (isolated windows), then one simultaneous `IF-A + IF-B` trial (using distinct client ports or request tags in `/sink`). Always stop `tshark` cleanly via `context` timeout (`-a duration:15`) and delete `.pcapng` captures afterward unless user requests retaining summary stats. |
| **Expected Behavior** | For `IF-B`-bound trial (non-default interface): `conn.LocalAddr()` shows `IF-B`'s IP; `GetIfEntry2` shows `ΔOutOctets ≥ 256 KiB` on `IF-B` and negligible background delta on `IF-A`; `tshark` on `IF-B` captures the full TCP handshake + `256 KiB` flow while `tshark` on `IF-A` captures **0 packets** matching `host <echo-ip> and tcp port 18080`. |
| **Failure Scenarios** | Npcap denies non-admin capture (`Access denied` — report and ask before elevating); background OS traffic inflates `GetIfEntry2` deltas (mitigated by strict Signal 3 wire capture); `tshark` filter omitted (prevented by hard-coding mandatory non-empty `host <ip> and tcp port <port>` check before spawn!); packet capture shows traffic egressing `IF-A` despite `LocalAddr` = `IF-B` (proves binding leak / weak host!). |
| **Safety Considerations** | **Strict capture filter mandatory** (`host <controlled-ip> and tcp port 18080`); zero unrelated private traffic captured; zero `.pcapng` files committed to Git (`.gitignore` already blocks `*.pcapng`); hard duration cap (`15s`); bounded payload (`256 KiB`). Delete temp captures after generating summary stats. |
| **Exact Acceptance Criteria** | 1. On isolated `IF-A` trial, **all 3 signals** confirm egress exclusively on `IF-A` (`0` matching packets on `IF-B`). 2. On isolated `IF-B` trial (non-default route!), **all 3 signals** confirm egress exclusively on `IF-B` (`0` matching packets on `IF-A`). 3. On concurrent `IF-A + IF-B` trial, `tshark` confirms each flow exits solely on its assigned interface with distinct source MAC & IP. 4. Temporary `.pcapng` files are cleaned up and default routes remain untouched. |
| **Verification Method** | Reproducible JSON summary table correlating Signal 1 + Signal 2 + Signal 3 side by side, plus `tshark -r <file> -q -z conv,tcp` output counts. |
| **Cleanup Procedure** | Terminate `tshark` processes cleanly, remove temporary `.pcapng` files, verify `git status` shows no stray captures, verify `Get-NetRoute 0.0.0.0/0` unchanged. |
| **Known Platform Limitations** | `GetIfEntry2` counters are host-wide per interface (noisy if user is browsing/streaming during the 2 s window). Wi-Fi offloading/TSO can merge frames so packet counts vary, though total byte counts and src MAC/IP remain accurate. |

---

## 4. Actual Results Recorded (Phase 0B Execution Log)

### 4.1 Read-Only Npcap Non-Admin Capability Check — **PASS**
- Current shell `IsAdmin`: `False` (non-administrator)
- `HKLM:\SYSTEM\CurrentControlSet\Services\npcap\Parameters`: `AdminOnly = 0`, `LoopbackSupport = 1`, `WinPcapCompatible = 0`, `Dot11Support = 0`, `DltNull = 1`
- `npcap` service: `Running` (`System`)
- `tshark -D` (non-admin, **no capture**): exit `0`, enumerated 10 capture interfaces including `Wi-Fi`, `Npcap Loopback Adapter`, `Ethernet`, and `etwdump`.
- **Conclusion:** Non-administrator capture is permitted by the existing Npcap configuration; no elevation or Npcap changes are needed for future `P04` (subject to `P04` approval).

### 4.2 P01 — Native Interface Identification & Classification — **PASS**
- **Location:** `experiments/p01_interface_identification/` (isolated; zero production directories modified)
- **Dependency change:** Promoted existing `golang.org/x/sys v0.49.0` from `// indirect` to direct `require` in `go.mod` (`go mod verify`: `all modules verified`; zero new dependencies added).
- **Important API discovery:** `golang.org/x/sys/windows@v0.49.0` already exposes `GetAdaptersAddresses`, `MibIfRow2`, `GetIfEntry2Ex` (`MibIfEntryNormal`), and `SocketAddress.IP()`, eliminating the need for custom `MIB_IF_ROW2` struct definitions or `NewLazyDLL` in `P01`.
- **Real Windows kernel findings:**
  1. `Npcap Loopback Adapter` (`ifIndex 4`) reports `IfType=IF_TYPE_ETHERNET_CSMACD(6)`, `HardwareInterface=true`, `ConnectorPresent=true`, `Oper=Up`, `Media=Connected`, and `TX/RX=1215752192 bps` — **proving** that relying solely on `IfType` + `HardwareInterface` would falsely treat Npcap Loopback as a physical Ethernet uplink. `P01` explicitly classifies it as `loopback` and excludes it from physical uplinks.
  2. `Wi-Fi` (`ifIndex 9`) is the sole `physical-wifi` operational uplink (`Oper=Up`, `IPv4Metric=55`, `Ipv6IfIndex=0`, gateway `192.0.2.1`, `192.0.2.10/24` *(sanitized RFC 5737 doc addresses)*, `TX/RX=72.2 Mbps` negotiated, `InOctets=1.43 GB`, `OutOctets=241.7 MB`).
  3. `Ethernet` (`ifIndex 15`) is `physical-ethernet` (`HW=true`, `Conn=true`, `Oper=Down`, `Admin=Up`, `Media=Disconnected`, `IPv4Metric=5`, APIPA `169.254.1.10/16` *(sanitized example)*).
  4. Wi-Fi Direct virtual adapters (`11`, `18`) and Bluetooth PAN (`16`) report `HardwareInterface=false` → classified `virtual-adapter`.
  5. `Loopback Pseudo-Interface 1` (`1`) reports `MTU=4294967295` in native IP Helper API (`GetIfEntry2Ex`), whereas Go's `net.Interfaces()` reported `MTU=-1` (signed `int32` wrap).
  6. **API count differences explained:** `P01` = **7** (matches unique `Get-NetIPInterface` interfaces 7/7); `Get-NetIPInterface` = **9** per-address-family rows (Loopback and Npcap Loopback have IPv4 + IPv6); `Get-NetAdapter -IncludeHidden` = **18** NDIS miniports (adds hidden WAN Miniports, Kernel Debug, Teredo/IP-HTTPS/6to4 pseudo-interfaces, omits Software Loopback); `Get-NetIPConfiguration` = **4**; `Get-NetAdapterStatistics` = **3**.
- **Tests:** `gofmt -l` clean, `go vet` exit `0`, `go test -v -race` PASS (3/3 test suites), `GOOS=linux go build` exit `0` (graceful unsupported-platform stub), `govulncheck` 0 vulnerabilities, JSON output validated via `ConvertFrom-Json` (`StdCount=7 NativeCount=7 Interfaces=7 Warnings=0`).
- **Day 01 follow-up (December 28, 2026):** All five audit defects (`P01-F01`–`P01-F05`: retry exhaustion, identity conflict uncertainty, tri-state `hasGateway`, `HardwareInterface=true` Npcap loopback regression test, and sentinel MTU normalization) were resolved and verified on native Windows 11.

## 5. Approval Gates & Unresolved Questions (For Architecture Review)

Before implementing or running `P01`–`P04`, please confirm:

1. **Second physical uplink for `P02`–`P04`:** Which second uplink will be used (wired Ethernet vs Android/iOS USB cellular tethering)? *(USB cellular tether is strongly preferred to avoid shared upstream fate.)*
2. **Controlled test endpoint location:** Where will `p00_echo_server` run (a second device on LAN, a phone/VM, or a user-provided cloud VM)? Confirm whether dual-uplink access reaches that endpoint and whether a temporary inbound port `18080` rule on that **endpoint** is acceptable.
3. **Npcap capture privilege check:** OK to test read-only whether non-admin `tshark` works on the existing Npcap install, and pause to ask before running any elevated `tshark` capture if required?
4. **Sequential approval recommendation:** Approve implementing and executing **`P01` first** (zero hardware dependencies, 100% read-only on this host) while preparing the second uplink and echo endpoint for `P02`–`P04`.
5. **IPv6 availability:** Do both planned uplinks have routable IPv6? If not, `IPV6_UNICAST_IF` tests in `P03` will be explicitly logged `NOT TESTED — no IPv6 uplink`.

---

## 6. Official Technical References

- Go `net` package (`Interfaces`, `Interface`, `Dialer.LocalAddr`, `Dialer.ControlContext`): https://pkg.go.dev/net
- Go `syscall.RawConn`: https://pkg.go.dev/syscall#RawConn
- `golang.org/x/sys/windows` (`GetAdaptersAddresses`, `SetsockoptInt`, `NotifyIpInterfaceChange`): https://pkg.go.dev/golang.org/x/sys/windows
- Microsoft Learn — `GetAdaptersAddresses`: https://learn.microsoft.com/en-us/windows/win32/api/iphlpapi/nf-iphlpapi-getadaptersaddresses
- Microsoft Learn — `GetBestRoute2` & `MIB_IPFORWARD_ROW2`: https://learn.microsoft.com/en-us/windows/win32/api/netioapi/nf-netioapi-getbestroute2
- Microsoft Learn — `GetIfEntry2` & `MIB_IF_ROW2`: https://learn.microsoft.com/en-us/windows/win32/api/netioapi/nf-netioapi-getifentry2
- Microsoft Learn — `NotifyIpInterfaceChange` & `CancelMibChangeNotify2`: https://learn.microsoft.com/en-us/windows/win32/api/netioapi/nf-netioapi-notifyipinterfacechange
- Microsoft Learn — `IPPROTO_IP` socket options (`IP_UNICAST_IF`, network byte order): https://learn.microsoft.com/en-us/windows/win32/winsock/ipproto-ip-socket-options
- Microsoft Learn — `IPPROTO_IPV6` socket options (`IPV6_UNICAST_IF`, host byte order): https://learn.microsoft.com/en-us/windows/win32/winsock/ipproto-ipv6-socket-options
- Microsoft Learn — Strong and Weak Host Models: https://learn.microsoft.com/en-us/archive/blogs/networking/strong-and-weak-host-models
- Wireshark `tshark` CLI documentation (`-D`, `-f` capture filters, `-a duration`): https://www.wireshark.org/docs/man-pages/tshark.html
