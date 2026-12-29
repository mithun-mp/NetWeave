package platform

import (
	"encoding/binary"
	"testing"

	"netweave.local/netweave/internal/domain"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }
func u32Ptr(v uint32) *uint32 { return &v }
func u64Ptr(v uint64) *uint64 { return &v }

func TestNormalizeResultRedactionAndClone(t *testing.T) {
	res := DiscoveryResult{
		Platform: "test",
		Status:   StatusComplete,
		Interfaces: []InterfaceObservation{
			{
				IfIndex:      5,
				Name:         "eth0\x00\n",
				FriendlyName: "Primary\tLAN",
				RawMTU:       domain.SentinelMTUUint32,
				Addresses: []AddressObservation{
					{IP: "198.51.100.10", Family: domain.AddressFamilyIPv4, PrefixLen: 24, Scope: "global"},
					{IP: "198.51.100.10", Family: domain.AddressFamilyIPv4, PrefixLen: 24, Scope: "global"},
					{IP: "fe80::1", Family: domain.AddressFamilyIPv6, PrefixLen: 64, Scope: "link-local", Zone: "5"},
				},
				Gateways:   []string{"198.51.100.1", " 198.51.100.1 ", ""},
				DNSServers: []string{"198.51.100.53"},
				Hints:      HardwareHints{MAC: strPtr("aa:bb:cc:dd:ee:ff")},
				LUID:       u64Ptr(12345),
			},
			{
				IfIndex: 1,
				Name:    "lo",
				RawMTU:  65536, // Linux loopback MTU must be preserved!
			},
		},
	}

	NormalizeResult(&res)

	// Sorted by IfIndex.
	if res.Interfaces[0].IfIndex != 1 || res.Interfaces[1].IfIndex != 5 {
		t.Fatalf("unexpected sort order: %d, %d", res.Interfaces[0].IfIndex, res.Interfaces[1].IfIndex)
	}
	// MTU sentinel -> nil; Linux loopback 65536 preserved.
	if res.Interfaces[0].EffectiveMTU == nil || *res.Interfaces[0].EffectiveMTU != 65536 {
		t.Errorf("loopback MTU 65536 not preserved: %v", res.Interfaces[0].EffectiveMTU)
	}
	if res.Interfaces[1].EffectiveMTU != nil {
		t.Errorf("sentinel MTU should normalize to nil, got %d", *res.Interfaces[1].EffectiveMTU)
	}
	// Sanitized labels + deduplicated addrs/gateways + unknown gateway stays nil.
	if res.Interfaces[1].Name != "eth0" || res.Interfaces[1].FriendlyName != "PrimaryLAN" {
		t.Errorf("labels not sanitized: %q / %q", res.Interfaces[1].Name, res.Interfaces[1].FriendlyName)
	}
	if len(res.Interfaces[1].Addresses) != 2 || len(res.Interfaces[1].Gateways) != 1 {
		t.Errorf("dedup failed: addrs=%d gw=%d", len(res.Interfaces[1].Addresses), len(res.Interfaces[1].Gateways))
	}
	if res.Interfaces[0].HasGateway != nil {
		t.Error("unknown gateway must remain nil")
	}

	// Redacted summary hides IPs, MACs, LUIDs, and gateways.
	sum := res.RedactedSummary()
	if sum.Count != 2 || !sum.Interfaces[1].HasIPv4 || !sum.Interfaces[1].HasIPv6 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	// Deep copy isolation.
	cp := res.Clone()
	*cp.Interfaces[1].Hints.MAC = "00:00:00:00:00:00"
	cp.Interfaces[1].Addresses[0].IP = "203.0.113.1"
	if *res.Interfaces[1].Hints.MAC != "aa:bb:cc:dd:ee:ff" || res.Interfaces[1].Addresses[0].IP != "198.51.100.10" {
		t.Fatal("Clone mutation leaked to original")
	}
}

func TestSafeSysfsName(t *testing.T) {
	for _, ok := range []string{"eth0", "wlan0", "enp3s0", "usb0"} {
		if !safeSysfsName(ok) {
			t.Errorf("expected safe name %q", ok)
		}
	}
	for _, bad := range []string{"", ".", "..", "../eth0", "a/b", "a\\b", "eth0\x00", "bad name"} {
		if safeSysfsName(bad) {
			t.Errorf("expected unsafe name %q rejected", bad)
		}
	}
}

func buildNLMsg(msgType, flags uint16, seq uint32, payload []byte) []byte {
	total := nlMsgHdrLen + len(payload)
	aligned := align4(total)
	buf := make([]byte, aligned)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(total))
	binary.LittleEndian.PutUint16(buf[4:6], msgType)
	binary.LittleEndian.PutUint16(buf[6:8], flags)
	binary.LittleEndian.PutUint32(buf[8:12], seq)
	copy(buf[nlMsgHdrLen:], payload)
	return buf
}

func buildRtAttr(attrType uint16, val []byte) []byte {
	total := rtAttrHdrLen + len(val)
	aligned := align4(total)
	buf := make([]byte, aligned)
	binary.LittleEndian.PutUint16(buf[0:2], uint16(total))
	binary.LittleEndian.PutUint16(buf[2:4], attrType)
	copy(buf[rtAttrHdrLen:], val)
	return buf
}

func TestParseNetlinkFixtures(t *testing.T) {
	// Valid RTM_NEWLINK with ifname, MTU=65536, operstate=UP(6), carrier=1, linkinfo kind="veth".
	var linkPayload []byte
	hdr := make([]byte, ifInfoMsgLen)
	binary.LittleEndian.PutUint16(hdr[2:4], 1) // ARPHRD_ETHER
	binary.LittleEndian.PutUint32(hdr[4:8], 7) // index 7
	linkPayload = append(linkPayload, hdr...)
	linkPayload = append(linkPayload, buildRtAttr(iflaIfName, []byte("veth0\x00"))...)
	mtuBytes := make([]byte, 4)
	binary.LittleEndian.PutUint32(mtuBytes, 65536)
	linkPayload = append(linkPayload, buildRtAttr(iflaMTU, mtuBytes)...)
	linkPayload = append(linkPayload, buildRtAttr(iflaOperState, []byte{6})...)
	linkPayload = append(linkPayload, buildRtAttr(iflaCarrier, []byte{1})...)
	linkPayload = append(linkPayload, buildRtAttr(iflaLinkInfo|rtaNested, buildRtAttr(iflaInfoKind, []byte("veth\x00")))...)

	// Valid RTM_NEWADDR IPv4.
	var addrPayload []byte
	ahdr := make([]byte, ifAddrMsgLen)
	ahdr[0] = 2  // AF_INET
	ahdr[1] = 24 // /24
	binary.LittleEndian.PutUint32(ahdr[4:8], 7)
	addrPayload = append(addrPayload, ahdr...)
	addrPayload = append(addrPayload, buildRtAttr(ifaLocal, []byte{198, 51, 100, 9})...)
	addrPayload = append(addrPayload, buildRtAttr(ifaLabel, []byte("veth0\x00"))...)

	stream := append(buildNLMsg(rtmNewLink, nlmFDumpIntr, 1, linkPayload), buildNLMsg(rtmNewAddr, 0, 1, addrPayload)...)
	stream = append(stream, buildNLMsg(nlMsgDone, 0, 1, []byte{0, 0, 0, 0})...)

	links, addrs, done, intr, warns, err := parseNetlinkStream(stream, binary.LittleEndian, 1)
	if err != nil || !done || !intr {
		t.Fatalf("unexpected parse result: done=%v intr=%v warns=%v err=%v", done, intr, warns, err)
	}
	if len(links) != 1 || links[0].Name != "veth0" || links[0].MTU != 65536 || links[0].LinkKind != "veth" || links[0].OperState != domain.OperStateUp {
		t.Fatalf("unexpected link: %+v", links)
	}
	if len(addrs) != 1 || addrs[0].IP != "198.51.100.9" || addrs[0].PrefixLen != 24 {
		t.Fatalf("unexpected addr: %+v", addrs)
	}

	// NLMSG_ERROR returns error.
	errPayload := make([]byte, 4)
	negOne := int32(-1)
	binary.LittleEndian.PutUint32(errPayload, uint32(negOne))
	if _, _, _, _, _, err := parseNetlinkStream(buildNLMsg(nlMsgError, 0, 1, errPayload), binary.LittleEndian, 1); err == nil {
		t.Error("expected NLMSG_ERROR failure")
	}

	// Truncated header & invalid length fail safely.
	if _, _, _, _, _, err := parseNetlinkStream([]byte{1, 2, 3}, binary.LittleEndian, 1); err == nil {
		t.Error("truncated header must fail")
	}
	badLen := make([]byte, 16)
	binary.LittleEndian.PutUint32(badLen[0:4], 8) // < 16
	if _, _, _, _, _, err := parseNetlinkStream(badLen, binary.LittleEndian, 1); err == nil {
		t.Error("length < nlMsgHdrLen must fail")
	}

	// Sequence mismatch produces warning (ignored safely).
	_, _, _, _, seqWarns, err := parseNetlinkStream(buildNLMsg(rtmNewLink, 0, 99, linkPayload), binary.LittleEndian, 1)
	if err != nil || len(seqWarns) == 0 {
		t.Errorf("expected seq mismatch warning, got warns=%v err=%v", seqWarns, err)
	}

	// DISC-02: NLMSG_OVERRUN and negative NLMSG_DONE errno fail safely.
	if _, _, _, intr, _, err := parseNetlinkStream(buildNLMsg(nlMsgOverrun, 0, 1, nil), binary.LittleEndian, 1); err == nil || !intr {
		t.Errorf("expected NLMSG_OVERRUN error + interrupted=true, got intr=%v err=%v", intr, err)
	}
	doneErr := make([]byte, 4)
	negFive := int32(-5)
	binary.LittleEndian.PutUint32(doneErr, uint32(negFive))
	if _, _, _, _, _, err := parseNetlinkStream(buildNLMsg(nlMsgDone, 0, 1, doneErr), binary.LittleEndian, 1); err == nil {
		t.Error("expected negative NLMSG_DONE errno failure")
	}
}

func FuzzParseNetlinkStream(f *testing.F) {
	f.Add([]byte{})
	f.Add(buildNLMsg(nlMsgDone, 0, 1, []byte{0, 0, 0, 0}))
	f.Add([]byte{16, 0, 0, 0, 16, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0})

	f.Fuzz(func(t *testing.T, data []byte) {
		// Must never panic on arbitrary malformed binary input.
		_, _, _, _, _, _ = parseNetlinkStream(data, binary.LittleEndian, 1)
	})
}
