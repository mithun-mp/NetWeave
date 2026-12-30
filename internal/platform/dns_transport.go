package platform

import (
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"netweave.local/netweave/internal/domain"
)

func newDNSTxID() (uint16, error) {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, domain.NewError(domain.ErrInternal, "DNS_RAND_FAILURE", "failed generating DNS transaction ID", err)
	}
	return binary.BigEndian.Uint16(b[:]), nil
}

func buildDNSQueryPacket(id uint16, fqdn string, recType DNSRecordType) ([]byte, error) {
	qt, err := recType.dnsMsgType()
	if err != nil {
		return nil, err
	}
	name, err := dnsmessage.NewName(fqdn)
	if err != nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "INVALID_DNS_NAME", "failed encoding DNS query name", err)
	}
	msg := dnsmessage.Message{
		Header: dnsmessage.Header{
			ID:               id,
			RecursionDesired: true,
		},
		Questions: []dnsmessage.Question{
			{
				Name:  name,
				Type:  qt,
				Class: dnsmessage.ClassINET,
			},
		},
	}
	pkt, err := msg.Pack()
	if err != nil {
		return nil, domain.NewError(domain.ErrInternal, "DNS_PACK_FAILED", "failed packing DNS query", err)
	}
	return pkt, nil
}

func exchangeDNSUDP(conn net.Conn, query []byte, deadline time.Time) ([]byte, error) {
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_DEADLINE_FAILED", "failed setting UDP deadline", err)
	}
	if _, err := conn.Write(query); err != nil {
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_UDP_WRITE_FAILED", "failed sending DNS UDP query", err)
	}
	buf := make([]byte, dnsMaxUDPSize)
	n, err := conn.Read(buf)
	if err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			return nil, domain.NewError(domain.ErrTimeout, "DNS_UDP_TIMEOUT", "DNS UDP response timed out", err)
		}
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_UDP_READ_FAILED", "failed reading DNS UDP response", err)
	}
	if n == 0 || n > dnsMaxUDPSize {
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_UDP_SIZE_INVALID", "invalid DNS UDP response length", nil)
	}
	return buf[:n], nil
}

// exchangeDNSTCP implements RFC 7766 DNS-over-TCP framing (2-byte big-endian length prefix).
func exchangeDNSTCP(conn net.Conn, query []byte, deadline time.Time) ([]byte, error) {
	if len(query) > dnsMaxTCPSize {
		return nil, domain.NewError(domain.ErrInvalidConfig, "DNS_QUERY_TOO_LARGE", "DNS TCP query exceeds 65535 bytes", nil)
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_DEADLINE_FAILED", "failed setting TCP DNS deadline", err)
	}
	frame := make([]byte, 2+len(query))
	binary.BigEndian.PutUint16(frame[:2], uint16(len(query)))
	copy(frame[2:], query)

	if err := writeAll(conn, frame); err != nil {
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_TCP_WRITE_FAILED", "failed writing DNS TCP frame", err)
	}
	var lenBuf [2]byte
	if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			return nil, domain.NewError(domain.ErrTimeout, "DNS_TCP_TIMEOUT", "DNS TCP length prefix timed out", err)
		}
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_TCP_READ_FAILED", "failed reading DNS TCP length prefix", err)
	}
	respLen := int(binary.BigEndian.Uint16(lenBuf[:]))
	if respLen == 0 || respLen > dnsMaxTCPSize {
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_TCP_FRAME_INVALID", "DNS TCP frame length invalid", nil)
	}
	resp := make([]byte, respLen)
	if _, err := io.ReadFull(conn, resp); err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			return nil, domain.NewError(domain.ErrTimeout, "DNS_TCP_TIMEOUT", "DNS TCP payload timed out", err)
		}
		return nil, domain.NewError(domain.ErrDNSFailure, "DNS_TCP_READ_FAILED", "incomplete DNS TCP payload", err)
	}
	return resp, nil
}

func writeAll(conn net.Conn, data []byte) error {
	for len(data) > 0 {
		n, err := conn.Write(data)
		if err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}
