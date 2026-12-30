package platform

import (
	"context"
	"encoding/binary"
	"runtime"
	"testing"
	"time"

	"netweave.local/netweave/internal/domain"
)

func buildLinkWithStatsAttr(bo binary.ByteOrder, attrType uint16, attrPayload []byte) []byte {
	nameBytes := append([]byte("eth0"), 0)
	nameAttrLen := rtAttrHdrLen + len(nameBytes)
	namePadded := align4(nameAttrLen)

	stAttrLen := rtAttrHdrLen + len(attrPayload)
	stPadded := align4(stAttrLen)

	payloadLen := ifInfoMsgLen + namePadded + stPadded
	msgLen := nlMsgHdrLen + payloadLen
	buf := make([]byte, msgLen)

	bo.PutUint32(buf[0:4], uint32(msgLen))
	bo.PutUint16(buf[4:6], rtmNewLink)
	bo.PutUint32(buf[8:12], 1)

	off := nlMsgHdrLen
	bo.PutUint16(buf[off+2:off+4], 1) // ARPHRD_ETHER
	bo.PutUint32(buf[off+4:off+8], 3) // ifIndex=3
	off += ifInfoMsgLen

	bo.PutUint16(buf[off:off+2], uint16(nameAttrLen))
	bo.PutUint16(buf[off+2:off+4], iflaIfName)
	copy(buf[off+rtAttrHdrLen:], nameBytes)
	off += namePadded

	bo.PutUint16(buf[off:off+2], uint16(stAttrLen))
	bo.PutUint16(buf[off+2:off+4], attrType)
	copy(buf[off+rtAttrHdrLen:], attrPayload)
	return buf
}

func TestNetlinkStats64And32Parsing(t *testing.T) {
	// 1. Valid IFLA_STATS64 (minimum 64-byte older-kernel layout + extended trailing bytes).
	s64 := make([]byte, 80)
	binary.LittleEndian.PutUint64(s64[0:8], 100)    // rx_packets
	binary.LittleEndian.PutUint64(s64[8:16], 200)   // tx_packets
	binary.LittleEndian.PutUint64(s64[16:24], 1024) // rx_bytes
	binary.LittleEndian.PutUint64(s64[24:32], 2048) // tx_bytes
	binary.LittleEndian.PutUint64(s64[32:40], 1)    // rx_errors
	binary.LittleEndian.PutUint64(s64[40:48], 2)    // tx_errors
	binary.LittleEndian.PutUint64(s64[48:56], 3)    // rx_dropped
	binary.LittleEndian.PutUint64(s64[56:64], 4)    // tx_dropped

	pkt64 := buildLinkWithStatsAttr(binary.LittleEndian, iflaStats64, s64)
	links, _, _, _, warns, err := parseNetlinkStream(pkt64, binary.LittleEndian, 1)
	if err != nil || len(warns) != 0 || len(links) != 1 || links[0].Stats == nil {
		t.Fatalf("STATS64 parse failed: links=%+v warns=%+v err=%v", links, warns, err)
	}
	st := links[0].Stats
	if st.Width != CounterWidth64 || st.Source != "linux-netlink-stats64" || *st.RxBytes != 1024 || *st.TxBytes != 2048 || *st.RxDiscards != 3 || *st.TxErrors != 2 {
		t.Fatalf("STATS64 values mismatch: %+v", st)
	}

	// 2. Fallback IFLA_STATS (32-bit).
	s32 := make([]byte, 32)
	binary.LittleEndian.PutUint32(s32[0:4], 10)
	binary.LittleEndian.PutUint32(s32[4:8], 20)
	binary.LittleEndian.PutUint32(s32[8:12], 512)
	binary.LittleEndian.PutUint32(s32[12:16], 768)
	pkt32 := buildLinkWithStatsAttr(binary.LittleEndian, iflaStats, s32)
	links, _, _, _, _, err = parseNetlinkStream(pkt32, binary.LittleEndian, 1)
	if err != nil || len(links) != 1 || links[0].Stats == nil || links[0].Stats.Width != CounterWidth32 || *links[0].Stats.RxBytes != 512 {
		t.Fatalf("STATS32 parse failed: links=%+v err=%v", links, err)
	}

	// 3. Truncated IFLA_STATS64 emits warning safely without panic.
	pktBad := buildLinkWithStatsAttr(binary.LittleEndian, iflaStats64, make([]byte, 16))
	links, _, _, _, warns, err = parseNetlinkStream(pktBad, binary.LittleEndian, 1)
	if err != nil || len(links) != 1 || links[0].Stats != nil || len(warns) == 0 {
		t.Fatalf("truncated STATS64 should warn safely: links=%+v warns=%+v err=%v", links, warns, err)
	}

	// 4. TEL-03: Malformed IFLA_STATS64 followed by IFLA_STATS must NOT silently downgrade to 32-bit!
	combo := buildLinkWithStatsAttr(binary.LittleEndian, iflaStats64, make([]byte, 16))
	extraLen := rtAttrHdrLen + 32
	extra := make([]byte, align4(extraLen))
	binary.LittleEndian.PutUint16(extra[0:2], uint16(extraLen))
	binary.LittleEndian.PutUint16(extra[2:4], iflaStats)
	binary.LittleEndian.PutUint32(extra[rtAttrHdrLen+8:rtAttrHdrLen+12], 999)
	combo = append(combo, extra...)
	binary.LittleEndian.PutUint32(combo[0:4], uint32(len(combo)))
	links, _, _, _, warns, err = parseNetlinkStream(combo, binary.LittleEndian, 1)
	if err != nil || len(links) != 1 || links[0].Stats != nil || len(warns) == 0 {
		t.Fatalf("malformed STATS64 must not downgrade to STATS32: links=%+v warns=%+v err=%v", links, warns, err)
	}
}

func TestNativeCounterReaderLive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := NewDiscoverer().Discover(ctx)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	var targets []CounterTarget
	for _, it := range res.Interfaces {
		targets = append(targets, CounterTarget{
			IfIndex:       it.IfIndex,
			LUID:          it.LUID,
			InterfaceGUID: it.InterfaceGUID,
			NativeName:    it.Name,
		})
	}
	start := time.Now()
	batch := NewCounterReader().ReadCounters(ctx, targets)
	dur := time.Since(start)
	if batch.Err != nil {
		t.Fatalf("ReadCounters failed: %v", batch.Err)
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		if len(batch.Counters) == 0 {
			t.Fatalf("expected >=1 counter observation on %s", runtime.GOOS)
		}
		var validBytes int
		for _, c := range batch.Counters {
			if c.RxBytes != nil && c.TxBytes != nil {
				validBytes++
			}
		}
		t.Logf("Native counters PASS (%s): targets=%d observed=%d valid_bytes=%d complete=%v dur=%v src=%s width=%s",
			batch.Platform, len(targets), len(batch.Counters), validBytes, batch.Complete, dur, batch.Counters[0].CounterSource, batch.Counters[0].Width)
	}

	// Canceled context fails honestly without partial success.
	cCtx, cCancel := context.WithCancel(context.Background())
	cCancel()
	cBatch := NewCounterReader().ReadCounters(cCtx, targets)
	if cBatch.Complete || cBatch.Err == nil {
		t.Fatalf("canceled ReadCounters must report incomplete+err: %+v", cBatch)
	}
	// Verify domain error category.
	if cat, ok := domain.CategoryOf(cBatch.Err); !ok || cat != domain.ErrCanceled {
		t.Fatalf("expected ErrCanceled, got %v", cBatch.Err)
	}
}
