// Experiment P01: Native Windows Network Interface Identification & Classification
// Read-only snapshot tool. Does not modify routes, DNS, firewalls, metrics, or adapters.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"
)

func fmtUint64Ptr(p *uint64, unit string) string {
	if p == nil {
		return "unavailable"
	}
	return fmt.Sprintf("%d %s", *p, unit)
}

func fmtBoolPtr(p *bool) string {
	if p == nil {
		return "unavailable"
	}
	return fmt.Sprintf("%t", *p)
}

func printHumanReport(r SnapshotReport) {
	fmt.Println("=== Phase 0B / P01: Native Network Interface Identification (READ-ONLY) ===")
	fmt.Printf("Timestamp (UTC): %s | Platform: %s/%s | Native API: %t\n", r.TimestampUTC, r.GOOS, r.GOARCH, r.NativeSupported)
	fmt.Printf("Counts: Go net.Interfaces()=%d | Native IP Helper=%d | Correlated=%d\n\n", r.StdCount, r.NativeCount, len(r.Interfaces))

	for _, ci := range r.Interfaces {
		name := "(unknown)"
		idx := -1
		if ci.Std != nil {
			name = ci.Std.Name
			idx = ci.Std.Index
		} else if ci.Native != nil {
			name = ci.Native.FriendlyName
			idx = int(ci.Native.IfIndex)
		}

		uncertainTag := ""
		if ci.Uncertain {
			uncertainTag = " [UNCERTAIN]"
		}
		fmt.Printf("[%d] %s  class=%s%s  correlation=%s\n", idx, name, ci.Classification, uncertainTag, ci.CorrelationStatus)
		fmt.Printf("    Basis: %v\n", ci.ClassificationBasis)

		if ci.Native != nil {
			n := ci.Native
			fmt.Printf("    Desc:       %s\n", n.Description)
			fmt.Printf("    IDs:        IfIndex=%d Ipv6IfIndex=%d LUID=%d AdapterGUID=%s\n", n.IfIndex, n.Ipv6IfIndex, n.LUID, n.AdapterGUID)
			if n.InterfaceGUID != "" {
				fmt.Printf("                InterfaceGUID=%s NetworkGUID=%s\n", n.InterfaceGUID, n.NetworkGUID)
			}
			mac := n.MAC
			if mac == "" {
				mac = "unavailable"
			}
			fmt.Printf("    Status:     Oper=%s Admin=%s Media=%s  HW=%s Filter=%s Conn=%s\n",
				n.OperStatusName, n.AdminStatus, n.MediaConnectState,
				fmtBoolPtr(n.HardwareInterface), fmtBoolPtr(n.FilterInterface), fmtBoolPtr(n.ConnectorPresent))
			_, mtuLabel := normalizeNativeMTU(n.MTU)
			fmt.Printf("    Type/MTU:   %s | MTU=%s | MAC=%s\n", n.IfTypeName, mtuLabel, mac)
			fmt.Printf("    Metrics:    IPv4=%d | IPv6=%d\n", n.Ipv4Metric, n.Ipv6Metric)
			fmt.Printf("    LinkSpeed*: TX=%s | RX=%s  (*negotiated rate, NOT throughput)\n",
				fmtUint64Ptr(n.TransmitLinkSpeed, "bps"), fmtUint64Ptr(n.ReceiveLinkSpeed, "bps"))
			fmt.Printf("    Counters:   InOctets=%s | OutOctets=%s\n",
				fmtUint64Ptr(n.InOctets, "B"), fmtUint64Ptr(n.OutOctets, "B"))
			if len(n.Gateways) > 0 {
				fmt.Printf("    Gateways:   %v (%s)\n", n.Gateways, fmtGatewayState(ci.HasGateway))
			} else {
				fmt.Printf("    Gateways:   %s\n", fmtGatewayState(ci.HasGateway))
			}
			for _, a := range n.Addresses {
				fmt.Printf("    Addr:       %s/%d (%s, %s)\n", a.IP, a.PrefixLength, a.Family, a.ScopeTag)
			}
			if len(n.Addresses) == 0 {
				fmt.Printf("    Addr:       none\n")
			}
		} else if ci.Std != nil {
			s := ci.Std
			mac := s.MAC
			if mac == "" {
				mac = "unavailable"
			}
			_, mtuLabel := normalizeStdMTU(s.MTU)
			fmt.Printf("    Std only:   MTU=%s MAC=%s Flags=%s\n", mtuLabel, mac, s.Flags)
			fmt.Printf("    Gateways:   %s\n", fmtGatewayState(ci.HasGateway))
			for _, a := range s.Addresses {
				fmt.Printf("    Addr:       %s/%d (%s, %s)\n", a.IP, a.PrefixLength, a.Family, a.ScopeTag)
			}
		}

		for _, note := range ci.CorrelationNotes {
			fmt.Printf("    Note:       %s\n", note)
		}
		fmt.Println()
	}

	if len(r.Warnings) > 0 {
		fmt.Println("Warnings:")
		for _, w := range r.Warnings {
			fmt.Printf("  - %s\n", w)
		}
		fmt.Println()
	}

	fmt.Println("Important Notes:")
	for _, n := range r.Notes {
		fmt.Printf("  - %s\n", n)
	}
}

func main() {
	jsonMode := flag.Bool("json", false, "output valid JSON instead of human-readable text")
	flag.Parse()

	stdList, stdWarnings, err := discoverStdInterfaces()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR (Stage 1): %v\n", err)
		os.Exit(1)
	}

	nativeList, nativeWarnings, nativeOK, err := discoverNativeAdapters()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR (Stage 2): %v\n", err)
		os.Exit(1)
	}

	allWarnings := append(stdWarnings, nativeWarnings...)
	correlated := correlateInterfaces(stdList, nativeList)

	report := SnapshotReport{
		TimestampUTC:    time.Now().UTC().Format(time.RFC3339),
		GOOS:            runtime.GOOS,
		GOARCH:          runtime.GOARCH,
		NativeSupported: nativeOK,
		StdCount:        len(stdList),
		NativeCount:     len(nativeList),
		Warnings:        allWarnings,
		Interfaces:      correlated,
		Notes: []string{
			"Negotiated TransmitLinkSpeed/ReceiveLinkSpeed is NOT measured throughput or available bandwidth.",
			"OperStatus=Up with an IP does NOT prove internet/destination reachability (no active probes run in P01).",
			"Interface names, MACs, and ifIndexes can change across reboots, hot-plugs, or driver updates; LUID/GUID are more specific within a host.",
		},
	}

	if *jsonMode {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(os.Stderr, "ERROR encoding JSON: %v\n", err)
			os.Exit(1)
		}
		return
	}

	printHumanReport(report)
}
