package platform

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"strings"

	"netweave.local/netweave/internal/domain"
)

// Standard Linux Netlink & rtnetlink constants (RFC / linux/netlink.h / linux/rtnetlink.h).
// Placed in a build-tag-free file so binary parser tests & fuzzers execute on both Windows and Linux.
const (
	nlMsgHdrLen = 16
	nlAlignTo   = 4

	nlMsgError   = 2
	nlMsgDone    = 3
	nlMsgOverrun = 4

	nlmFDumpIntr = 0x10

	rtmNewLink = 16
	rtmNewAddr = 20

	ifInfoMsgLen = 16
	ifAddrMsgLen = 8

	rtAttrHdrLen = 4
	rtaNested    = 1 << 15

	iflaAddress     = 1
	iflaIfName      = 3
	iflaMTU         = 4
	iflaStats       = 7
	iflaOperState   = 16
	iflaLinkInfo    = 18
	iflaStats64     = 23
	iflaCarrier     = 33
	iflaPermAddress = 54

	iflaInfoKind = 1

	ifaAddress = 1
	ifaLocal   = 2
	ifaLabel   = 3

	maxNetlinkMessages = 4096
)

type rawLinkStats struct {
	Source     string
	Width      CounterWidth
	RxPackets  *uint64
	TxPackets  *uint64
	RxBytes    *uint64
	TxBytes    *uint64
	RxErrors   *uint64
	TxErrors   *uint64
	RxDiscards *uint64
	TxDiscards *uint64
}

type rawLinkMsg struct {
	Index        uint32
	ARPHrdType   uint16
	Flags        uint32
	Name         string
	MTU          uint32
	HasMTU       bool
	OperState    domain.OperState
	Carrier      *bool
	MAC          *string
	PermanentMAC *string
	LinkKind     string
	Stats        *rawLinkStats
}

type rawAddrMsg struct {
	Index     uint32
	Family    uint8 // AF_INET=2, AF_INET6=10
	PrefixLen uint8
	Scope     uint8
	IP        string
	Label     string
}

func align4(n int) int {
	return (n + nlAlignTo - 1) &^ (nlAlignTo - 1)
}

// parseNetlinkStream parses a Netlink datagram buffer with strict length, alignment, sequence,
// NLMSG_ERROR, NLMSG_DONE, NLM_F_DUMP_INTR, and message-count bounds (zero unsafe pointers).
func parseNetlinkStream(
	data []byte,
	bo binary.ByteOrder,
	expectedSeq uint32,
) (links []rawLinkMsg, addrs []rawAddrMsg, done bool, interrupted bool, warnings []Warning, err error) {
	offset := 0
	count := 0
	for offset < len(data) {
		count++
		if count > maxNetlinkMessages {
			return links, addrs, false, interrupted, warnings, domain.NewError(domain.ErrResourceExhausted, "NL_TOO_MANY_MSGS", "netlink response exceeded message limit", nil)
		}
		if len(data)-offset < nlMsgHdrLen {
			return links, addrs, false, interrupted, warnings, domain.NewError(domain.ErrInternal, "NL_TRUNCATED_HDR", "truncated netlink message header", nil)
		}
		msgLen := int(bo.Uint32(data[offset : offset+4]))
		msgType := bo.Uint16(data[offset+4 : offset+6])
		msgFlags := bo.Uint16(data[offset+6 : offset+8])
		msgSeq := bo.Uint32(data[offset+8 : offset+12])

		if msgLen < nlMsgHdrLen || offset+msgLen > len(data) {
			return links, addrs, false, interrupted, warnings, domain.NewError(domain.ErrInternal, "NL_BAD_LEN", "invalid netlink message length", nil)
		}
		if expectedSeq != 0 && msgSeq != expectedSeq {
			warnings = append(warnings, Warning{Code: "NL_SEQ_MISMATCH", Message: "ignored netlink message with unexpected sequence number"})
			next := offset + align4(msgLen)
			if next <= offset {
				break
			}
			offset = next
			continue
		}
		if msgFlags&nlmFDumpIntr != 0 {
			interrupted = true
		}

		payload := data[offset+nlMsgHdrLen : offset+msgLen]
		switch msgType {
		case nlMsgDone:
			if len(payload) >= 4 {
				if errnoVal := int32(bo.Uint32(payload[0:4])); errnoVal < 0 {
					return links, addrs, false, interrupted, warnings, domain.NewError(domain.ErrInternal, "NL_DONE_ERR", fmt.Sprintf("netlink NLMSG_DONE returned errno %d", -errnoVal), nil)
				}
			}
			done = true
			return links, addrs, done, interrupted, warnings, nil
		case nlMsgOverrun:
			return links, addrs, false, true, warnings, domain.NewError(domain.ErrResourceExhausted, "NL_OVERRUN", "netlink reported NLMSG_OVERRUN (lost kernel messages)", nil)
		case nlMsgError:
			if len(payload) < 4 {
				return links, addrs, false, interrupted, warnings, domain.NewError(domain.ErrInternal, "NL_TRUNCATED_ERR", "truncated netlink error payload", nil)
			}
			errnoVal := int32(bo.Uint32(payload[0:4]))
			if errnoVal != 0 {
				return links, addrs, false, interrupted, warnings, domain.NewError(domain.ErrInternal, "NL_ERROR", fmt.Sprintf("netlink returned errno %d", -errnoVal), nil)
			}
		case rtmNewLink:
			link, w, pErr := parseLinkMessage(payload, bo)
			if pErr != nil {
				warnings = append(warnings, Warning{Code: "NL_BAD_LINK", Message: pErr.Error()})
			} else {
				links = append(links, link)
				warnings = append(warnings, w...)
			}
		case rtmNewAddr:
			addr, w, pErr := parseAddrMessage(payload, bo)
			if pErr != nil {
				warnings = append(warnings, Warning{Code: "NL_BAD_ADDR", Message: pErr.Error()})
			} else {
				addrs = append(addrs, addr)
				warnings = append(warnings, w...)
			}
		}

		step := align4(msgLen)
		if step <= 0 || offset+step > len(data) {
			break
		}
		offset += step
	}
	return links, addrs, done, interrupted, warnings, nil
}

func parseLinkMessage(payload []byte, bo binary.ByteOrder) (rawLinkMsg, []Warning, error) {
	if len(payload) < ifInfoMsgLen {
		return rawLinkMsg{}, nil, fmt.Errorf("truncated ifinfomsg (%d bytes)", len(payload))
	}
	msg := rawLinkMsg{
		ARPHrdType: bo.Uint16(payload[2:4]),
		Index:      bo.Uint32(payload[4:8]),
		Flags:      bo.Uint32(payload[8:12]),
		OperState:  domain.OperStateUnknown,
	}
	var warnings []Warning
	sawStats64 := false
	err := walkRtAttrs(payload[ifInfoMsgLen:], bo, func(attrType uint16, val []byte) {
		switch attrType {
		case iflaIfName:
			msg.Name = sanitizeLabel(strings.TrimRight(string(val), "\x00"))
		case iflaMTU:
			if len(val) == 4 {
				msg.MTU = bo.Uint32(val)
				msg.HasMTU = true
			}
		case iflaAddress:
			if len(val) > 0 && len(val) <= 32 {
				s := net.HardwareAddr(val).String()
				msg.MAC = &s
			}
		case iflaPermAddress:
			if len(val) > 0 && len(val) <= 32 {
				s := net.HardwareAddr(val).String()
				msg.PermanentMAC = &s
			}
		case iflaOperState:
			if len(val) >= 1 {
				msg.OperState = linuxOperState(val[0])
			}
		case iflaCarrier:
			if len(val) >= 1 {
				b := val[0] != 0
				msg.Carrier = &b
			}
		case iflaStats64:
			sawStats64 = true
			if st, ok := parseStats64(val, bo); ok {
				msg.Stats = st
			} else {
				// Do NOT silently downgrade to IFLA_STATS after a malformed IFLA_STATS64 (TEL-03).
				msg.Stats = nil
				warnings = append(warnings, Warning{Code: "NL_BAD_STATS64", Interface: msg.Name, Message: "truncated IFLA_STATS64 attribute"})
			}
		case iflaStats:
			// Use 32-bit stats strictly as fallback when no IFLA_STATS64 attribute was present.
			if !sawStats64 && msg.Stats == nil {
				if st, ok := parseStats32(val, bo); ok {
					msg.Stats = st
				} else {
					warnings = append(warnings, Warning{Code: "NL_BAD_STATS32", Interface: msg.Name, Message: "truncated IFLA_STATS attribute"})
				}
			}
		case iflaLinkInfo:
			_ = walkRtAttrs(val, bo, func(subType uint16, subVal []byte) {
				if subType == iflaInfoKind {
					msg.LinkKind = sanitizeLabel(strings.TrimRight(string(subVal), "\x00"))
				}
			})
		}
	})
	if err != nil {
		warnings = append(warnings, Warning{Code: "NL_BAD_LINK_ATTR", Interface: msg.Name, Message: err.Error()})
	}
	return msg, warnings, nil
}

func parseAddrMessage(payload []byte, bo binary.ByteOrder) (rawAddrMsg, []Warning, error) {
	if len(payload) < ifAddrMsgLen {
		return rawAddrMsg{}, nil, fmt.Errorf("truncated ifaddrmsg (%d bytes)", len(payload))
	}
	msg := rawAddrMsg{
		Family:    payload[0],
		PrefixLen: payload[1],
		Scope:     payload[3],
		Index:     bo.Uint32(payload[4:8]),
	}
	var localIP, addrIP string
	var warnings []Warning
	err := walkRtAttrs(payload[ifAddrMsgLen:], bo, func(attrType uint16, val []byte) {
		switch attrType {
		case ifaLocal:
			if ip, ok := parseRawIP(msg.Family, val); ok {
				localIP = ip
			}
		case ifaAddress:
			if ip, ok := parseRawIP(msg.Family, val); ok {
				addrIP = ip
			}
		case ifaLabel:
			msg.Label = sanitizeLabel(strings.TrimRight(string(val), "\x00"))
		}
	})
	if err != nil {
		warnings = append(warnings, Warning{Code: "NL_BAD_ADDR_ATTR", Interface: msg.Label, Message: err.Error()})
	}
	if localIP != "" {
		msg.IP = localIP
	} else {
		msg.IP = addrIP
	}
	if msg.IP == "" {
		return rawAddrMsg{}, warnings, fmt.Errorf("ifaddrmsg missing valid IP")
	}
	return msg, warnings, nil
}

func walkRtAttrs(buf []byte, bo binary.ByteOrder, fn func(attrType uint16, val []byte)) error {
	offset := 0
	for offset < len(buf) {
		if len(buf)-offset < rtAttrHdrLen {
			return fmt.Errorf("truncated rtattr header")
		}
		attrLen := int(bo.Uint16(buf[offset : offset+2]))
		rawType := bo.Uint16(buf[offset+2 : offset+4])
		if attrLen < rtAttrHdrLen || offset+attrLen > len(buf) {
			return fmt.Errorf("invalid rtattr length %d", attrLen)
		}
		attrType := rawType &^ rtaNested
		fn(attrType, buf[offset+rtAttrHdrLen:offset+attrLen])
		step := align4(attrLen)
		if step <= 0 || offset+step > len(buf) {
			break
		}
		offset += step
	}
	return nil
}

func parseRawIP(family uint8, raw []byte) (string, bool) {
	if family == 2 && len(raw) == 4 {
		addr := netip.AddrFrom4([4]byte(raw))
		return addr.String(), true
	}
	if family == 10 && len(raw) == 16 {
		addr := netip.AddrFrom16([16]byte(raw))
		return addr.String(), true
	}
	return "", false
}

func parseStats64(val []byte, bo binary.ByteOrder) (*rawLinkStats, bool) {
	// struct rtnl_link_stats64 begins with 8 uint64 fields (64 bytes minimum across Linux kernels).
	if len(val) < 64 {
		return nil, false
	}
	u := func(off int) *uint64 {
		v := bo.Uint64(val[off : off+8])
		return &v
	}
	return &rawLinkStats{
		Source:     "linux-netlink-stats64",
		Width:      CounterWidth64,
		RxPackets:  u(0),
		TxPackets:  u(8),
		RxBytes:    u(16),
		TxBytes:    u(24),
		RxErrors:   u(32),
		TxErrors:   u(40),
		RxDiscards: u(48),
		TxDiscards: u(56),
	}, true
}

func parseStats32(val []byte, bo binary.ByteOrder) (*rawLinkStats, bool) {
	// struct rtnl_link_stats begins with 8 uint32 fields (32 bytes minimum).
	if len(val) < 32 {
		return nil, false
	}
	u := func(off int) *uint64 {
		v := uint64(bo.Uint32(val[off : off+4]))
		return &v
	}
	return &rawLinkStats{
		Source:     "linux-netlink-stats32",
		Width:      CounterWidth32,
		RxPackets:  u(0),
		TxPackets:  u(4),
		RxBytes:    u(8),
		TxBytes:    u(12),
		RxErrors:   u(16),
		TxErrors:   u(20),
		RxDiscards: u(24),
		TxDiscards: u(28),
	}, true
}

func linuxOperState(code uint8) domain.OperState {
	// RFC 2863 / Linux IF_OPER_* codes: 6=UP, 2=DOWN, 5=DORMANT, 4=LOWERLAYERDOWN, 3=NOTPRESENT.
	switch code {
	case 6:
		return domain.OperStateUp
	case 2, 3, 4, 5:
		return domain.OperStateDown
	default:
		return domain.OperStateUnknown
	}
}
