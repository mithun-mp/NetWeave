package main

import (
	"fmt"
	"strings"
)

// NDIS_PHYSICAL_MEDIUM values from Windows ntddndis.h (subset used for classification hints).
const (
	ndisMediumNative80211 uint32 = 9  // NdisPhysicalMediumNative802_11
	ndisMedium8023        uint32 = 14 // NdisPhysicalMedium802_3
)

// Windows IF_TYPE values mirrored here so classify.go stays 100% OS-portable for unit tests.
const (
	ianaIfTypeEthernet = 6
	ianaIfTypeLoopback = 24
	ianaIfTypeWiFi     = 71
	ianaIfTypeTunnel   = 131
)

func hasExternalIP(addrs []AddressInfo) bool {
	for _, a := range addrs {
		if a.ScopeTag == "unicast" {
			return true
		}
	}
	return false
}

// correlateInterfaces matches Go net.Interface records with native Windows records
// using interface index first (and verifying name alignment). Conflicting records
// are explicitly flagged rather than silently merged.
func correlateInterfaces(stdList []StdInterfaceRecord, nativeList []NativeAdapterRecord) []CorrelatedInterface {
	nativeByIdx := make(map[int][]NativeAdapterRecord, len(nativeList))
	usedNative := make(map[uint64]bool, len(nativeList))
	ambiguousNative := make(map[uint64]bool)

	for _, n := range nativeList {
		// Use IfIndex when non-zero; fall back to Ipv6IfIndex only if IfIndex is 0.
		key := int(n.IfIndex)
		if key == 0 && n.Ipv6IfIndex != 0 {
			key = int(n.Ipv6IfIndex)
		}
		nativeByIdx[key] = append(nativeByIdx[key], n)
	}

	var out []CorrelatedInterface

	for i := range stdList {
		s := stdList[i]
		matches := nativeByIdx[s.Index]

		if len(matches) == 0 {
			ci := CorrelatedInterface{
				CorrelationStatus: CorrelationStdOnly,
				CorrelationNotes:  []string{"no native adapter matched Go ifIndex"},
				Std:               &s,
			}
			ci.HasExternalIP = hasExternalIP(s.Addresses)
			ci.Classification, ci.ClassificationBasis, ci.Uncertain = classifyInterface(&s, nil)
			out = append(out, ci)
			continue
		}

		if len(matches) > 1 {
			// Ambiguous native records share the same index — preserve conflict explicitly.
			for _, m := range matches {
				ambiguousNative[m.LUID] = true
			}
			ci := CorrelatedInterface{
				CorrelationStatus: CorrelationConflict,
				CorrelationNotes:  []string{fmt.Sprintf("multiple (%d) native records share ifIndex %d; not merged", len(matches), s.Index)},
				Std:               &s,
			}
			ci.HasExternalIP = hasExternalIP(s.Addresses)
			ci.Classification, ci.ClassificationBasis, ci.Uncertain = classifyInterface(&s, nil)
			ci.Uncertain = true
			out = append(out, ci)
			continue
		}

		n := matches[0]
		usedNative[n.LUID] = true
		ci := CorrelatedInterface{
			CorrelationStatus: CorrelationMatched,
			Std:               &s,
			Native:            &n,
		}

		// Record non-fatal discrepancies rather than hiding them.
		hasIdentityConflict := false
		if n.FriendlyName != "" && !strings.EqualFold(s.Name, n.FriendlyName) {
			ci.CorrelationStatus = CorrelationConflict
			hasIdentityConflict = true
			ci.CorrelationNotes = append(ci.CorrelationNotes,
				fmt.Sprintf("name mismatch: std=%q native=%q (same ifIndex %d)", s.Name, n.FriendlyName, s.Index))
		}
		if s.MAC != "" && n.MAC != "" && !strings.EqualFold(s.MAC, n.MAC) {
			ci.CorrelationStatus = CorrelationConflict
			hasIdentityConflict = true
			ci.CorrelationNotes = append(ci.CorrelationNotes,
				fmt.Sprintf("MAC mismatch: std=%q native=%q", s.MAC, n.MAC))
		}
		if n.IfIndex != 0 && n.Ipv6IfIndex != 0 && n.IfIndex != n.Ipv6IfIndex {
			ci.CorrelationNotes = append(ci.CorrelationNotes,
				fmt.Sprintf("IPv4 ifIndex (%d) differs from IPv6 ifIndex (%d)", n.IfIndex, n.Ipv6IfIndex))
		}

		ci.HasExternalIP = hasExternalIP(n.Addresses) || hasExternalIP(s.Addresses)
		ci.HasGateway = boolPtr(len(n.Gateways) > 0)
		ci.Classification, ci.ClassificationBasis, ci.Uncertain = classifyInterface(&s, &n)
		if hasIdentityConflict {
			ci.Uncertain = true
			ci.ClassificationBasis = append(ci.ClassificationBasis,
				"identity conflict detected (name/MAC mismatch); interface marked uncertain and must not qualify for path selection")
		}
		out = append(out, ci)
	}

	// Append native-only records (or unmerged conflicting records) that were not paired.
	for i := range nativeList {
		n := nativeList[i]
		if usedNative[n.LUID] {
			continue
		}
		status := CorrelationNativeOnly
		note := "present in native IP Helper API but absent from Go net.Interfaces()"
		if ambiguousNative[n.LUID] {
			status = CorrelationConflict
			note = "unmerged due to duplicate native ifIndex conflict"
		}
		ci := CorrelatedInterface{
			CorrelationStatus: status,
			CorrelationNotes:  []string{note},
			Native:            &n,
			HasExternalIP:     hasExternalIP(n.Addresses),
			HasGateway:        boolPtr(len(n.Gateways) > 0),
		}
		ci.Classification, ci.ClassificationBasis, ci.Uncertain = classifyInterface(nil, &n)
		if ambiguousNative[n.LUID] {
			ci.Uncertain = true
		}
		out = append(out, ci)
	}

	return out
}

// classifyInterface combines native kernel flags, IANA IfType, and medium metadata
// (falling back cautiously when metadata is missing or ambiguous).
// It never treats adapter names alone as authoritative proof of physical hardware.
func classifyInterface(std *StdInterfaceRecord, native *NativeAdapterRecord) (InterfaceClass, []string, bool) {
	var basis []string

	// Loopback checks (highest priority: kernel IANA type or Go FlagLoopback).
	if native != nil && native.IfType == ianaIfTypeLoopback {
		basis = append(basis, "IfType=IF_TYPE_SOFTWARE_LOOPBACK(24)")
		return ClassLoopback, basis, false
	}
	if std != nil && std.IsLoopback {
		basis = append(basis, "std.Flags includes loopback")
		return ClassLoopback, basis, false
	}

	if native == nil {
		basis = append(basis, "native metadata unavailable; cannot verify hardware type")
		return ClassUnknown, basis, true
	}

	// Tunnel check (IANA type or non-zero TunnelType).
	if native.IfType == ianaIfTypeTunnel || native.TunnelType != 0 {
		basis = append(basis, fmt.Sprintf("IfType=%s, TunnelType=%d", native.IfTypeName, native.TunnelType))
		return ClassTunnel, basis, false
	}

	// Kernel HardwareInterface flag (from MIB_IF_ROW2.InterfaceAndOperStatusFlags).
	if native.HardwareInterface != nil && !*native.HardwareInterface {
		basis = append(basis, "MIB_IF_ROW2.HardwareInterface=false")
		if strings.Contains(strings.ToLower(native.Description), "loopback") {
			basis = append(basis, "description hints loopback virtual adapter (still not a physical uplink)")
		}
		if native.FilterInterface != nil && *native.FilterInterface {
			basis = append(basis, "MIB_IF_ROW2.FilterInterface=true")
		}
		return ClassVirtual, basis, false
	}

	// Known virtual loopback hint (e.g., Npcap Loopback Adapter can report IfType=6 and HardwareInterface=false/true).
	descLower := strings.ToLower(native.Description)
	if strings.Contains(descLower, "npcap loopback") {
		basis = append(basis, fmt.Sprintf("description=%q indicates virtual Npcap loopback adapter (excluded from physical uplinks)", native.Description))
		if native.HardwareInterface != nil {
			basis = append(basis, fmt.Sprintf("HardwareInterface=%t", *native.HardwareInterface))
		}
		return ClassLoopback, basis, false
	}

	// Physical Wi-Fi evidence.
	if native.IfType == ianaIfTypeWiFi {
		basis = append(basis, "IfType=IF_TYPE_IEEE80211(71)")
		if native.HardwareInterface != nil {
			basis = append(basis, fmt.Sprintf("HardwareInterface=%t", *native.HardwareInterface))
		}
		if native.PhysicalMediumType != nil && *native.PhysicalMediumType == ndisMediumNative80211 {
			basis = append(basis, "PhysicalMediumType=Native802_11(9)")
		}
		uncertain := native.HardwareInterface == nil
		if uncertain {
			basis = append(basis, "HardwareInterface flag unavailable (MIB query missing)")
		}
		return ClassPhysicalWiFi, basis, uncertain
	}

	// Physical Ethernet evidence.
	if native.IfType == ianaIfTypeEthernet {
		// Detect common non-physical Ethernet-like software adapters cautiously.
		if strings.Contains(descLower, "virtual") || strings.Contains(descLower, "wi-fi direct") || strings.Contains(descLower, "bluetooth") {
			basis = append(basis, fmt.Sprintf("IfType=Ethernet(6) but description=%q indicates non-physical/virtual/PAN adapter", native.Description))
			if native.HardwareInterface != nil {
				basis = append(basis, fmt.Sprintf("HardwareInterface=%t", *native.HardwareInterface))
			}
			return ClassVirtual, basis, true
		}
		basis = append(basis, "IfType=IF_TYPE_ETHERNET_CSMACD(6)")
		if native.HardwareInterface != nil && *native.HardwareInterface {
			basis = append(basis, "HardwareInterface=true")
		}
		if native.ConnectorPresent != nil {
			basis = append(basis, fmt.Sprintf("ConnectorPresent=%t", *native.ConnectorPresent))
		}
		if native.PhysicalMediumType != nil && *native.PhysicalMediumType == ndisMedium8023 {
			basis = append(basis, "PhysicalMediumType=802_3(14)")
		}
		uncertain := native.HardwareInterface == nil
		if uncertain {
			basis = append(basis, "HardwareInterface flag unavailable; classification uncertain")
		}
		return ClassPhysicalEthernet, basis, uncertain
	}

	basis = append(basis, fmt.Sprintf("unclassified IfType=%s", native.IfTypeName))
	return ClassUnknown, basis, true
}
