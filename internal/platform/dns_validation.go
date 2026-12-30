package platform

import (
	"fmt"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"netweave.local/netweave/internal/domain"
)

const (
	dnsMaxNameLen    = 253
	dnsMaxLabelLen   = 63
	dnsMaxCNAMEDepth = 8
	dnsMaxAnswers    = 32
	dnsMaxUDPSize    = 4096
	dnsMaxTCPSize    = 65535
)

// DNSRecordType represents supported scoped DNS query types (MVP: A and AAAA).
type DNSRecordType string

const (
	DNSTypeA    DNSRecordType = "A"
	DNSTypeAAAA DNSRecordType = "AAAA"
)

func (t DNSRecordType) dnsMsgType() (dnsmessage.Type, error) {
	switch t {
	case DNSTypeA:
		return dnsmessage.TypeA, nil
	case DNSTypeAAAA:
		return dnsmessage.TypeAAAA, nil
	default:
		return 0, domain.NewError(domain.ErrInvalidConfig, "UNSUPPORTED_DNS_TYPE", "only A and AAAA DNS queries are supported", nil)
	}
}

// ValidateAndNormalizeHostname enforces strict ASCII / A-label RFC 1035 hostnames.
// Returns (normalizedFQDNWithTrailingDot, isLiteralIP, literalAddr, error).
// Literal IPs bypass DNS; hostnames never expand search suffixes.
func ValidateAndNormalizeHostname(raw string) (string, bool, netip.Addr, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false, netip.Addr{}, domain.NewError(domain.ErrInvalidConfig, "EMPTY_HOSTNAME", "hostname must not be empty", nil)
	}
	if strings.ContainsAny(s, " \t\r\n/?#@:\\") {
		return "", false, netip.Addr{}, domain.NewError(domain.ErrInvalidConfig, "INVALID_HOSTNAME_CHAR", "hostname contains whitespace or URL delimiter", nil)
	}
	// Literal IP bypass check (no DNS query allowed).
	if addr, err := netip.ParseAddr(s); err == nil {
		if addr.Is4In6() || addr.IsUnspecified() || addr.IsMulticast() || addr == ipv4BroadcastAddr {
			return "", true, netip.Addr{}, domain.NewError(domain.ErrInvalidConfig, "INVALID_DEST_IP", "invalid literal IP address", nil)
		}
		return "", true, addr, nil
	}

	// Reject non-ASCII (IDN requires pre-encoded punycode A-labels in MVP).
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x21 || c > 0x7e {
			return "", false, netip.Addr{}, domain.NewError(domain.ErrInvalidConfig, "NON_ASCII_HOSTNAME", "hostname must be valid ASCII or pre-encoded A-label", nil)
		}
	}

	trimmed := strings.TrimSuffix(s, ".")
	if trimmed == "" || len(trimmed) > dnsMaxNameLen {
		return "", false, netip.Addr{}, domain.NewError(domain.ErrInvalidConfig, "INVALID_HOSTNAME_LEN", "hostname length must be 1..253 bytes", nil)
	}
	labels := strings.Split(trimmed, ".")
	for _, lbl := range labels {
		if len(lbl) == 0 || len(lbl) > dnsMaxLabelLen {
			return "", false, netip.Addr{}, domain.NewError(domain.ErrInvalidConfig, "INVALID_DNS_LABEL", "DNS label length must be 1..63 bytes", nil)
		}
		if lbl[0] == '-' || lbl[len(lbl)-1] == '-' {
			return "", false, netip.Addr{}, domain.NewError(domain.ErrInvalidConfig, "INVALID_DNS_LABEL", "DNS label must not start or end with hyphen", nil)
		}
		for i := 0; i < len(lbl); i++ {
			c := lbl[i]
			ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
			if !ok {
				return "", false, netip.Addr{}, domain.NewError(domain.ErrInvalidConfig, "INVALID_DNS_LABEL", "DNS label contains invalid character", nil)
			}
		}
	}
	return strings.ToLower(trimmed) + ".", false, netip.Addr{}, nil
}

// SelectDNSServers validates and deduplicates authorized literal DNS server addresses.
// It NEVER substitutes public DNS or system default resolvers.
func SelectDNSServers(servers DNSServerSet) ([]netip.AddrPort, error) {
	switch servers.Availability {
	case DNSServersUnavailable:
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_SERVERS_UNAVAILABLE", "per-interface DNS metadata unavailable and no authorized server configured", nil)
	case DNSServersConfirmedEmpty:
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_SERVERS_EMPTY", "no DNS servers configured for selected interface", nil)
	case DNSServersKnown:
	default:
		return nil, domain.NewError(domain.ErrInvalidConfig, "DNS_SERVER_SET_INVALID", "invalid DNS server set availability state", nil)
	}
	if len(servers.Servers) == 0 {
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_SERVERS_EMPTY", "DNS server list is empty", nil)
	}
	seen := make(map[string]struct{}, len(servers.Servers))
	out := make([]netip.AddrPort, 0, len(servers.Servers))
	for _, ap := range servers.Servers {
		if !ap.IsValid() || ap.Port() == 0 {
			return nil, domain.NewError(domain.ErrInvalidConfig, "INVALID_DNS_SERVER", "DNS server must be a valid literal IP and non-zero port", nil)
		}
		addr := ap.Addr()
		if addr.Is4In6() || addr.IsUnspecified() || addr.IsMulticast() || addr == ipv4BroadcastAddr {
			return nil, domain.NewError(domain.ErrInvalidConfig, "INVALID_DNS_SERVER", "DNS server IP must not be mapped, unspecified, multicast, or broadcast", nil)
		}
		k := ap.String()
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, ap)
	}
	return out, nil
}

// ParsedDNSResponse holds validated records returned from ParseAndValidateDNSResponse.
type ParsedDNSResponse struct {
	Truncated bool
	Addrs     []netip.Addr
	MinTTL    time.Duration
}

// ParseAndValidateDNSResponse parses a wire-format RFC 1035 response strictly using
// golang.org/x/net/dns/dnsmessage (zero custom name-compression code!).
// Enforces TX ID, response flag, opcode, question match, RCODE, TC bit, bounded CNAME
// chains with loop detection, record length checks, and ignores unrelated Additional records.
func ParseAndValidateDNSResponse(raw []byte, expectedID uint16, expectedFQDN string, recType DNSRecordType) (ParsedDNSResponse, error) {
	wantType, err := recType.dnsMsgType()
	if err != nil {
		return ParsedDNSResponse{}, err
	}
	var p dnsmessage.Parser
	hdr, err := p.Start(raw)
	if err != nil {
		return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_MALFORMED", "failed parsing DNS header", err)
	}
	if hdr.ID != expectedID {
		return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_TXID_MISMATCH", "DNS response transaction ID mismatch", nil)
	}
	if !hdr.Response {
		return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_NOT_RESPONSE", "DNS message missing QR response flag", nil)
	}
	if hdr.OpCode != 0 {
		return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_UNEXPECTED_OPCODE", "DNS response opcode must be QUERY", nil)
	}

	// Validate matching single question.
	q, err := p.Question()
	if err != nil {
		return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_QUESTION_MISSING", "DNS response missing question section", err)
	}
	qName := strings.ToLower(q.Name.String())
	if qName != strings.ToLower(expectedFQDN) || q.Class != dnsmessage.ClassINET || q.Type != wantType {
		return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_QUESTION_MISMATCH", "DNS response question did not match query", nil)
	}
	if err := p.SkipAllQuestions(); err != nil {
		return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_MALFORMED_QUESTIONS", "malformed extra DNS questions", err)
	}

	// Check truncation BEFORE rejecting empty answers so caller retries via TCP on same path.
	if hdr.Truncated {
		return ParsedDNSResponse{Truncated: true}, nil
	}

	switch hdr.RCode {
	case dnsmessage.RCodeSuccess:
	case dnsmessage.RCodeNameError:
		return ParsedDNSResponse{}, domain.NewErrorWithRetry(domain.ErrDNSFailure, "DNS_NXDOMAIN", "domain does not exist", false, nil)
	case dnsmessage.RCodeServerFailure:
		return ParsedDNSResponse{}, domain.NewErrorWithRetry(domain.ErrDNSFailure, "DNS_SERVFAIL", "DNS server returned SERVFAIL", true, nil)
	case dnsmessage.RCodeRefused:
		return ParsedDNSResponse{}, domain.NewErrorWithRetry(domain.ErrDNSFailure, "DNS_REFUSED", "DNS server refused query", false, nil)
	default:
		return ParsedDNSResponse{}, domain.NewErrorWithRetry(domain.ErrDNSFailure, "DNS_RCODE_ERROR", fmt.Sprintf("DNS error rcode=%d", hdr.RCode), false, nil)
	}

	// Collect only CNAME, A, and AAAA records from Answer section (ignore Additional completely!).
	cnames := make(map[string]string)
	cnameTTL := make(map[string]uint32)
	type rrAddr struct {
		addr netip.Addr
		ttl  uint32
	}
	addrsByName := make(map[string][]rrAddr)

	for {
		rh, aErr := p.AnswerHeader()
		if aErr == dnsmessage.ErrSectionDone {
			break
		}
		if aErr != nil {
			return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_MALFORMED_ANSWER", "failed parsing DNS answer header", aErr)
		}
		owner := strings.ToLower(rh.Name.String())
		if rh.Class != dnsmessage.ClassINET {
			if err := p.SkipAnswer(); err != nil {
				return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_MALFORMED_ANSWER", "failed skipping non-IN answer", err)
			}
			continue
		}
		switch rh.Type {
		case dnsmessage.TypeCNAME:
			cn, err := p.CNAMEResource()
			if err != nil {
				return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_MALFORMED_CNAME", "failed parsing CNAME record", err)
			}
			cnames[owner] = strings.ToLower(cn.CNAME.String())
			cnameTTL[owner] = rh.TTL
		case dnsmessage.TypeA:
			ar, err := p.AResource()
			if err != nil {
				return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_MALFORMED_A", "failed parsing A record", err)
			}
			ip := netip.AddrFrom4(ar.A)
			if ip.IsUnspecified() || ip.IsMulticast() || ip == ipv4BroadcastAddr {
				continue
			}
			addrsByName[owner] = append(addrsByName[owner], rrAddr{addr: ip, ttl: rh.TTL})
		case dnsmessage.TypeAAAA:
			ar, err := p.AAAAResource()
			if err != nil {
				return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_MALFORMED_AAAA", "failed parsing AAAA record", err)
			}
			ip := netip.AddrFrom16(ar.AAAA)
			if ip.Is4In6() || ip.IsUnspecified() || ip.IsMulticast() {
				continue
			}
			addrsByName[owner] = append(addrsByName[owner], rrAddr{addr: ip, ttl: rh.TTL})
		default:
			if err := p.SkipAnswer(); err != nil {
				return ParsedDNSResponse{}, domain.NewError(domain.ErrDNSFailure, "DNS_MALFORMED_ANSWER", "failed skipping answer RR", err)
			}
		}
	}

	// Follow bounded CNAME chain with explicit cycle detection starting at queried name.
	cur := strings.ToLower(expectedFQDN)
	visited := map[string]bool{cur: true}
	var minTTL uint32
	hasTTL := false
	updateTTL := func(t uint32) {
		if !hasTTL || t < minTTL {
			minTTL = t
			hasTTL = true
		}
	}

	for hop := 0; ; hop++ {
		if list := addrsByName[cur]; len(list) > 0 {
			var out []netip.Addr
			seenIP := make(map[netip.Addr]struct{}, len(list))
			for _, item := range list {
				if recType == DNSTypeA && !item.addr.Is4() {
					continue
				}
				if recType == DNSTypeAAAA && !item.addr.Is6() {
					continue
				}
				if _, dup := seenIP[item.addr]; dup {
					continue
				}
				seenIP[item.addr] = struct{}{}
				out = append(out, item.addr)
				updateTTL(item.ttl)
				if len(out) >= dnsMaxAnswers {
					break
				}
			}
			if len(out) > 0 {
				return ParsedDNSResponse{
					Addrs:  out,
					MinTTL: time.Duration(minTTL) * time.Second,
				}, nil
			}
		}
		next, hasCN := cnames[cur]
		if !hasCN {
			break
		}
		if hop >= dnsMaxCNAMEDepth {
			return ParsedDNSResponse{}, domain.NewErrorWithRetry(domain.ErrDNSFailure, "DNS_CNAME_DEPTH", "CNAME chain exceeded maximum depth", false, nil)
		}
		if visited[next] {
			return ParsedDNSResponse{}, domain.NewErrorWithRetry(domain.ErrDNSFailure, "DNS_CNAME_LOOP", "CNAME alias loop detected", false, nil)
		}
		visited[next] = true
		updateTTL(cnameTTL[cur])
		cur = next
	}

	return ParsedDNSResponse{}, domain.NewErrorWithRetry(domain.ErrDNSFailure, "DNS_NODATA", "domain exists without requested record type", false, nil)
}
