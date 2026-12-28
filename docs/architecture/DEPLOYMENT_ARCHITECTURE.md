# NetWeave Orchestration — Deployment Architecture

**Document ID:** `NW-ARCH-DEP-01`<br>
**Phase:** 01.2 — Software Architecture<br>
**Related Diagram:** [diagrams/05_deployment_architecture.mmd](diagrams/05_deployment_architecture.mmd)

---

## 1. Deployment Topologies

| Deployment Target | Artifact | Services Initialized (Composition Root) | Privilege Model | Verification Status |
|---|---|---|---|---|
| **Windows 10/11 Desktop** | `netweave-desktop.exe` (Wails v3 + WebView2, `CGO=0`/`1`) | `domain`, `security`, `diag`, `store` (desktop DB), `platform` (win), `netintel`, `orchestrator` (shared allocator + 3× SOCKS5), `transfer` (sender), `app`, Wails UI | **Target:** Unprivileged standard user (no UAC, no service) | Toolchain & `P01` verified; production app pending |
| **Linux / Kali Desktop** | `netweave-desktop` (Wails v3 + CGO + GTK4/WebKitGTK 6.0) | Same as Windows desktop with `platform` (linux) | **Target:** Unprivileged on kernel `>= 5.7` (one-shot `SO_BINDTODEVICE`; rebind needs `CAP_NET_RAW`) | **Unverified on native Linux** |
| **Headless Peer Receiver** | `netweave-receiver` (standalone Go CLI, zero GUI/WebView) | **Only** `domain`, `security`, `diag`, `store` (receiver DB), `transfer` (receiver mode). **No** UI, SOCKS5, `platform` probes, or `netintel` | **Target:** Unprivileged user | Design only |
| **Optional Future Privileged Helper** | *Deferred beyond 60-day MVP* | Only if future phases approve WFP/Netlink policy routing or capture | Isolated least-privilege IPC helper | **Deferred** |

*Executable isolation (`ARC-06`):* Sharing Go packages between `netweave-desktop` and `netweave-receiver` does **not** mean sharing SQLite database files or runtime state. Each executable initializes its own isolated DB file, config, and lifecycle.

*Note on frontend bindings:* Because `**/frontend/bindings/` is excluded from Git, building `netweave-desktop` from a clean clone requires running `wails3 generate bindings` (Wails CLI `v3.0.0`). Headless `internal/*` packages and `netweave-receiver` build with plain `go build` (zero Node.js/Wails dependency).

---

## 2. Sender / Receiver & Network Reachability Boundaries

```mermaid
flowchart LR
    subgraph Local["Sender Host (Unprivileged User)"]
        App["Browser / curl / CLI<br/>(explicit opt-in)"]
        NW["netweave-desktop<br/>SOCKS5: 10801-10803 (loopback)"]
        IF1["Uplink A<br/>(e.g. Wi-Fi)"]
        IF2["Uplink B<br/>(e.g. USB Tether / Ethernet)"]
        App -->|"Loopback TCP"| NW
        NW -->|"Bound socket A"| IF1
        NW -->|"Bound socket B"| IF2
    end

    subgraph Edge["Access Networks / NAT / CGNAT"]
        N1["ISP / Router A"]
        N2["ISP / Cellular B"]
    end

    subgraph Peer["Controlled Receiver Host"]
        RCV["netweave-receiver<br/>(TLS 1.3 + Auth)"]
        DIR["Confined Output Root<br/>(+ temp staging)"]
        RCV --> DIR
    end

    IF1 --> N1 -->|"Must be reachable"| RCV
    IF2 --> N2 -->|"Must be reachable"| RCV
```

### Critical Deployment Constraints
1. **No assumption of universal reachability:** Both uplinks must independently reach `netweave-receiver` (LAN peer, port-forwarded host, or reachable VM). Carrier-grade NAT (CGNAT) and corporate firewalls frequently block inbound peer ports; **cloud relay infrastructure is deferred**.
2. **Shared-fate check:** Two physical interfaces behind the same router/ISP share an upstream bottleneck. `P02` checks observed client egress IPs and warns users rather than promising additive throughput.
3. **Egress is not assumed from binding alone:** Physical egress through the intended interface must be confirmed empirically via `P03`–`P04` (socket + `GetIfEntry2` + filtered `tshark`/`tcpdump`).
4. **Local multi-user trust boundary:** Loopback (`127.0.0.1`/`::1`) SOCKS5 ports are reachable by **other local processes/users** on shared hosts. NetWeave documents this risk and supports optional RFC 1929 authentication; non-loopback binds refuse startup without auth.
5. **Address-family differences:** If one uplink is IPv4-only (`Ipv6IfIndex=0`) and another is dual-stack, NetWeave dials explicit `"tcp4"`/`"tcp6"` per path rather than assuming symmetric IPv6 reachability.
6. **Zero unauthorized OS changes:** Standard deployment executes zero route, firewall, DNS, metric, or registry mutations (`NFR-13`). Temporary inbound firewall rules for `netweave-receiver` are configured explicitly by the operator **on the receiver host**.

## 3. Data & Secret Storage Locations

- **Config & SQLite DB:** OS standard per-user app-data directory (`%AppData%\NetWeave` on Windows, `$XDG_CONFIG_HOME/netweave` / `$XDG_DATA_HOME/netweave` on Linux).
- **Receiver output directory:** Explicitly configured writable root; temp staging files reside inside the confined boundary.
- **Secrets (TLS private keys, auth tokens):** Stored outside Git and never logged in plaintext; future OS keyring integration is optional after MVP.
