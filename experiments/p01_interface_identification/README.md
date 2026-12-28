# Experiment P01 — Native Windows Network Interface Identification

A **strictly read-only** Go snapshot program that correlates Go's portable `net.Interfaces()` output with Windows IP Helper API metadata (`GetAdaptersAddresses` and `GetIfEntry2Ex`) without modifying any network configuration.

## File Map (Portable vs Windows-Specific)

| File | Scope | Role |
|---|---|---|
| `main.go` | Portable | Entry point, CLI `--json` flag, human-readable & JSON printing |
| `types.go` | Portable | Plain structs for Stage 1–6 data |
| `discover_std.go` | Portable | **Stage 1:** Go `net.Interfaces()` + IP scope tagging (`unicast`, `apipa`, `loopback`, `link-local`) |
| `discover_windows.go` | **Windows only** (`//go:build windows`) | **Stages 2 & 5:** `GetAdaptersAddresses` (bounded retry via `fetchAdaptersAddresses`) + `GetIfEntry2Ex` via `golang.org/x/sys/windows` |
| `discover_windows_test.go` | **Windows only** (`//go:build windows`) | Retry-exhaustion, overflow, cap, `ERROR_NO_DATA`, and non-retryable error tests |
| `discover_other.go` | **Non-Windows** (`//go:build !windows`) | Graceful stub returning unsupported-platform warning |
| `classify.go` | Portable | **Stages 3 & 4:** Correlation (flagging conflicts as `uncertain: true`) + cautious classification |
| `p01_test.go` | Portable | Unit tests using mock structs (incl. RFC 5737 fixtures, `HW=true` Npcap loopback, tri-state gateway, MTU sentinels) |

## How Data Flows

1. `discoverStdInterfaces()` calls Go's `net.Interfaces()` and `iface.Addrs()`, normalizing invalid/sentinel MTU (`-1` or `<= 0`) to `effectiveMtu: null` while retaining raw `mtu`.
2. `discoverNativeAdapters()` calls Windows `GetAdaptersAddresses` via `fetchAdaptersAddresses` (returning an explicit error if `ERROR_BUFFER_OVERFLOW` exhausts retries — never traversing an invalid buffer) and `GetIfEntry2Ex` (keyed by `LUID`) for `AdminStatus`, `MediaConnectState`, `HardwareInterface` bitflag, and octet counters. Native sentinel MTU (`4294967295` / `0xffffffff`) is normalized to `effectiveMtu: null`.
3. `correlateInterfaces()` pairs Go and native records by interface index, **refusing to silently merge** conflicting names/MACs or duplicate indexes and forcing `uncertain: true` on any identity conflict. `hasGateway` is a tri-state nullable boolean (`true` = present, `false` = confirmed absent, `null` = source unavailable, e.g. `go-only`).
4. `classifyInterface()` combines kernel `HardwareInterface` flags, IANA `IfType`, and cautious fallback rules (including the observed Windows Npcap Loopback case where `IfType=6` and `HardwareInterface=true`), keeping `uncertain: true` whenever metadata is missing or ambiguous.
5. `main()` prints either a readable report (labeling unavailable sentinel MTUs and tri-state gateways explicitly) or indented JSON (`--json`).

## Key Go Concepts Used

- **Build constraints (`//go:build windows`):** Lets Windows-only syscalls live beside portable code without breaking Linux builds.
- **Explicit error returns & wrapping (`%w`):** Every OS or address call checks `err != nil` immediately.
- **Pointers for optional/unavailable values (`*uint64`, `*bool`):** Distinguishes `0` (actually zero bytes) from `nil` (counter unavailable).
- **`unsafe` confinement:** Only two minimal uses in `discover_windows.go` (passing the Go-allocated buffer to `GetAdaptersAddresses` and reading the null-terminated C string `AdapterName`). Both are commented and bounded.

## Running & Debugging

```powershell
cd <PROJECT_ROOT>

# Human-readable output
go run ./experiments/p01_interface_identification

# Valid JSON output
go run ./experiments/p01_interface_identification --json

# Unit tests + data-race detector (requires GCC)
$env:CGO_ENABLED = "1"
go test -v -race ./experiments/p01_interface_identification

# Step-through debugging with Delve
dlv debug ./experiments/p01_interface_identification
```

## Identifier Lifetime & Stability Limits

- **Name / FriendlyName:** User-renameable; not stable across machines or renames.
- **IfIndex / Ipv6IfIndex:** Can differ between IPv4 and IPv6 and may change if adapters are recreated.
- **MAC:** Missing on loopback/tunnels; can be randomized on Wi-Fi.
- **LUID / InterfaceGUID / NetworkGUID:** More specific on Windows within a host, though `NetworkGUID` changes when joining a different network profile.

## Important Caution

A reported `TransmitLinkSpeed` / `ReceiveLinkSpeed` is the **negotiated PHY/driver rate** (e.g., Wi-Fi link rate or virtual adapter speed), **not** measured throughput or available internet bandwidth. Likewise, `OperStatus=Up` with an IP does **not** confirm internet or destination reachability.
