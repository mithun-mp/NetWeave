package main

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func bptr(v bool) *bool { return &v }

func TestClassifyIP(t *testing.T) {
	tests := []struct {
		ip     string
		family string
		scope  string
	}{
		{"192.0.2.10", "ipv4", "unicast"}, // RFC 5737 TEST-NET-1
		{"127.0.0.1", "ipv4", "loopback"},
		{"169.254.1.10", "ipv4", "apipa"},
		{"::1", "ipv6", "loopback"},
		{"fe80::1", "ipv6", "link-local"},
		{"2001:db8::1", "ipv6", "unicast"},
	}
	for _, tc := range tests {
		fam, scope := classifyIP(net.ParseIP(tc.ip))
		if fam != tc.family || scope != tc.scope {
			t.Fatalf("classifyIP(%s) = (%s,%s), want (%s,%s)", tc.ip, fam, scope, tc.family, tc.scope)
		}
	}
	if fam, scope := classifyIP(nil); fam != "unknown" || scope != "unknown" {
		t.Fatalf("classifyIP(nil) = (%s,%s), want (unknown,unknown)", fam, scope)
	}
}

func TestClassifyInterfaceVariants(t *testing.T) {
	// Physical Wi-Fi
	c, _, unc := classifyInterface(
		&StdInterfaceRecord{Index: 9, Name: "Wi-Fi"},
		&NativeAdapterRecord{IfType: 71, HardwareInterface: bptr(true), Description: "Generic Wi-Fi 6 Adapter"},
	)
	if c != ClassPhysicalWiFi || unc {
		t.Fatalf("Wi-Fi: got (%s, uncertain=%t)", c, unc)
	}

	// Physical Ethernet
	c, _, unc = classifyInterface(
		&StdInterfaceRecord{Index: 15, Name: "Ethernet"},
		&NativeAdapterRecord{IfType: 6, HardwareInterface: bptr(true), Description: "Generic PCIe GbE Adapter"},
	)
	if c != ClassPhysicalEthernet || unc {
		t.Fatalf("Ethernet: got (%s, uncertain=%t)", c, unc)
	}

	// Npcap Loopback Adapter (HardwareInterface=false generic virtual branch)
	c, _, _ = classifyInterface(
		&StdInterfaceRecord{Index: 4, Name: "Npcap Loopback Adapter"},
		&NativeAdapterRecord{IfType: 6, HardwareInterface: bptr(false), Description: "Npcap Loopback Adapter"},
	)
	if c == ClassPhysicalEthernet || c == ClassPhysicalWiFi {
		t.Fatalf("Npcap Loopback (HW=false) wrongly classified as physical uplink: %s", c)
	}

	// Npcap Loopback Adapter (observed Windows kernel case: IfType=6 and HardwareInterface=true)
	// Regression test for P01-F04: ensures the explicit Npcap exception branch executes.
	c, basis, unc := classifyInterface(
		&StdInterfaceRecord{Index: 4, Name: "Npcap Loopback Adapter"},
		&NativeAdapterRecord{
			IfType:            6,
			IfTypeName:        "IF_TYPE_ETHERNET_CSMACD(6)",
			HardwareInterface: bptr(true),
			ConnectorPresent:  bptr(true),
			Description:       "Npcap Loopback Adapter",
		},
	)
	if c != ClassLoopback || unc {
		t.Fatalf("Npcap Loopback (HW=true): got (%s, uncertain=%t), want (loopback, false)", c, unc)
	}
	basisJoined := strings.Join(basis, " | ")
	if !strings.Contains(strings.ToLower(basisJoined), "npcap loopback") || !strings.Contains(basisJoined, "HardwareInterface=true") {
		t.Fatalf("Npcap Loopback (HW=true) did not hit explicit exception branch; basis=%q", basisJoined)
	}

	// Tunnel
	c, _, unc = classifyInterface(nil, &NativeAdapterRecord{IfType: 131, IfTypeName: "IF_TYPE_TUNNEL(131)", TunnelType: 15})
	if c != ClassTunnel || unc {
		t.Fatalf("Tunnel: got (%s, uncertain=%t)", c, unc)
	}

	// Unknown IfType preserves uncertainty
	c, _, unc = classifyInterface(nil, &NativeAdapterRecord{IfType: 999, IfTypeName: "IF_TYPE_999", HardwareInterface: bptr(true)})
	if c != ClassUnknown || !unc {
		t.Fatalf("Unknown: got (%s, uncertain=%t), want (unknown, true)", c, unc)
	}

	// Std-only missing native metadata preserves uncertainty
	c, _, unc = classifyInterface(&StdInterfaceRecord{Index: 99, Name: "mystery"}, nil)
	if c != ClassUnknown || !unc {
		t.Fatalf("Std-only: got (%s, uncertain=%t), want (unknown, true)", c, unc)
	}

	// Software loopback
	c, _, unc = classifyInterface(&StdInterfaceRecord{Index: 1, IsLoopback: true}, &NativeAdapterRecord{IfType: 24})
	if c != ClassLoopback || unc {
		t.Fatalf("Loopback: got (%s, uncertain=%t)", c, unc)
	}
}

func TestCorrelateConflictAndMissingMAC(t *testing.T) {
	stdList := []StdInterfaceRecord{
		{Index: 9, Name: "Wi-Fi", MAC: "aa:bb:cc:dd:ee:01", Addresses: []AddressInfo{{IP: "10.0.0.5", Family: "ipv4", PrefixLength: 24, ScopeTag: "unicast"}}},
		{Index: 12, Name: "RenamedA", MAC: "aa:bb:cc:dd:ee:12", Addresses: []AddressInfo{}},
		{Index: 20, Name: "Weird", MAC: "", Addresses: []AddressInfo{}},
		{Index: 25, Name: "GoOnly", MAC: "", Addresses: []AddressInfo{}},
	}
	nativeList := []NativeAdapterRecord{
		{IfIndex: 9, Ipv6IfIndex: 9, LUID: 100, FriendlyName: "Wi-Fi", MAC: "aa:bb:cc:dd:ee:99", IfType: 71, HardwareInterface: bptr(true), Gateways: []string{"10.0.0.1"}},
		{IfIndex: 12, Ipv6IfIndex: 12, LUID: 120, FriendlyName: "RenamedB", MAC: "aa:bb:cc:dd:ee:12", IfType: 6, HardwareInterface: bptr(true)},
		{IfIndex: 20, Ipv6IfIndex: 20, LUID: 200, FriendlyName: "AliasA", IfType: 6},
		{IfIndex: 20, Ipv6IfIndex: 20, LUID: 201, FriendlyName: "AliasB", IfType: 6},
		{IfIndex: 30, Ipv6IfIndex: 31, LUID: 300, FriendlyName: "NativeOnly", IfType: 131, TunnelType: 1},
	}

	got := correlateInterfaces(stdList, nativeList)
	// Expected 7 entries:
	// 0: Wi-Fi (MAC mismatch conflict -> uncertain, hasGateway=true)
	// 1: RenamedA/RenamedB (name mismatch conflict -> uncertain, hasGateway=false)
	// 2: Weird (ambiguous Go record conflict -> uncertain, hasGateway=nil)
	// 3: GoOnly (go-only -> uncertain, hasGateway=nil)
	// 4: AliasA (unmerged conflict due to duplicate ifIndex 20 -> hasGateway=false)
	// 5: AliasB (unmerged conflict due to duplicate ifIndex 20 -> hasGateway=false)
	// 6: NativeOnly (native-only -> hasGateway=false)
	if len(got) != 7 {
		t.Fatalf("expected 7 correlated entries, got %d", len(got))
	}
	// P01-F02: MAC mismatch and name mismatch MUST propagate Uncertain=true.
	if got[0].CorrelationStatus != CorrelationConflict || !got[0].Uncertain {
		t.Fatalf("expected MAC mismatch conflict+uncertain on entry 0, got %s (uncertain=%t)", got[0].CorrelationStatus, got[0].Uncertain)
	}
	if got[1].CorrelationStatus != CorrelationConflict || !got[1].Uncertain {
		t.Fatalf("expected name mismatch conflict+uncertain on entry 1, got %s (uncertain=%t)", got[1].CorrelationStatus, got[1].Uncertain)
	}
	if got[2].CorrelationStatus != CorrelationConflict || !got[2].Uncertain {
		t.Fatalf("expected ambiguous duplicate-index conflict on entry 2, got %s (uncertain=%t)", got[2].CorrelationStatus, got[2].Uncertain)
	}
	if got[3].CorrelationStatus != CorrelationStdOnly || got[3].HasGateway != nil {
		t.Fatalf("expected go-only with nil HasGateway (unavailable) on entry 3, got status=%s hasGateway=%v", got[3].CorrelationStatus, got[3].HasGateway)
	}
	if got[4].CorrelationStatus != CorrelationConflict || !got[4].Uncertain {
		t.Fatalf("expected conflict on unmerged AliasA, got %s (uncertain=%t)", got[4].CorrelationStatus, got[4].Uncertain)
	}
	if got[5].CorrelationStatus != CorrelationConflict || !got[5].Uncertain {
		t.Fatalf("expected conflict on unmerged AliasB, got %s (uncertain=%t)", got[5].CorrelationStatus, got[5].Uncertain)
	}
	if got[6].CorrelationStatus != CorrelationNativeOnly {
		t.Fatalf("expected native-only on entry 6, got %s", got[6].CorrelationStatus)
	}

	// P01-F03: verify tri-state gateway semantics (true / false / nil) + JSON round-trip.
	if got[0].HasGateway == nil || !*got[0].HasGateway {
		t.Fatalf("expected entry 0 HasGateway=true, got %v", got[0].HasGateway)
	}
	if got[1].HasGateway == nil || *got[1].HasGateway {
		t.Fatalf("expected entry 1 HasGateway=false, got %v", got[1].HasGateway)
	}
	if got[2].HasGateway != nil {
		t.Fatalf("expected entry 2 HasGateway=nil (unavailable), got %v", *got[2].HasGateway)
	}
	if fmtGatewayState(got[0].HasGateway) != "present" || fmtGatewayState(got[1].HasGateway) != "none" || fmtGatewayState(got[3].HasGateway) != "unavailable" {
		t.Fatalf("unexpected fmtGatewayState outputs")
	}

	// Verify valid JSON serialization with zero panics and preserved null/true/false values.
	data, err := json.Marshal(SnapshotReport{Interfaces: got})
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var raw struct {
		Interfaces []map[string]any `json:"interfaces"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("raw JSON unmarshal failed: %v", err)
	}
	if raw.Interfaces[0]["hasGateway"] != true || raw.Interfaces[1]["hasGateway"] != false || raw.Interfaces[3]["hasGateway"] != nil {
		t.Fatalf("unexpected JSON hasGateway tri-state encoding: [0]=%#v [1]=%#v [3]=%#v",
			raw.Interfaces[0]["hasGateway"], raw.Interfaces[1]["hasGateway"], raw.Interfaces[3]["hasGateway"])
	}

	var roundTrip SnapshotReport
	if err := json.Unmarshal(data, &roundTrip); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if len(roundTrip.Interfaces) != 7 {
		t.Fatalf("JSON round-trip count mismatch: %d", len(roundTrip.Interfaces))
	}
	if roundTrip.Interfaces[3].HasGateway != nil {
		t.Fatalf("expected nil HasGateway after JSON round-trip, got %v", *roundTrip.Interfaces[3].HasGateway)
	}
}

// TestNormalizeMTU covers P01-F05 sentinel handling for both native uint32 and Go int representations.
func TestNormalizeMTU(t *testing.T) {
	if eff, lbl := normalizeNativeMTU(1500); eff == nil || *eff != 1500 || lbl != "1500" {
		t.Fatalf("native 1500: got (%v, %q)", eff, lbl)
	}
	if eff, lbl := normalizeNativeMTU(4294967295); eff != nil || !strings.Contains(lbl, "sentinel") {
		t.Fatalf("native sentinel 4294967295: got (%v, %q)", eff, lbl)
	}
	if eff, lbl := normalizeNativeMTU(0); eff != nil || !strings.Contains(lbl, "unavailable") {
		t.Fatalf("native 0: got (%v, %q)", eff, lbl)
	}

	if eff, lbl := normalizeStdMTU(1500); eff == nil || *eff != 1500 || lbl != "1500" {
		t.Fatalf("std 1500: got (%v, %q)", eff, lbl)
	}
	if eff, lbl := normalizeStdMTU(-1); eff != nil || !strings.Contains(lbl, "sentinel") {
		t.Fatalf("std sentinel -1: got (%v, %q)", eff, lbl)
	}
	if eff, lbl := normalizeStdMTU(0); eff != nil || !strings.Contains(lbl, "unavailable") {
		t.Fatalf("std 0: got (%v, %q)", eff, lbl)
	}
}
