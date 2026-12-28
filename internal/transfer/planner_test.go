package transfer

import (
	"errors"
	"math"
	"testing"

	"netweave.local/netweave/internal/domain"
)

func TestSegmentPlanATV14(t *testing.T) {
	// ATV-14: total=2,621,440 B (2.5 MiB), seg=1,048,576 B (1 MiB) -> 3 segments.
	const tx = domain.TransferID("tx_atv14")
	plan, err := NewSegmentPlan(2621440, DefaultSegmentSize)
	if err != nil {
		t.Fatalf("NewSegmentPlan failed: %v", err)
	}
	if plan.SegmentCount != 3 || plan.EmptyFile {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	want := []struct {
		id     domain.SegmentID
		offset int64
		length int64
	}{
		{0, 0, 1048576},
		{1, 1048576, 1048576},
		{2, 2097152, 524288},
	}
	for _, w := range want {
		seg, err := plan.Segment(tx, w.id)
		if err != nil {
			t.Fatalf("Segment(%d) failed: %v", w.id, err)
		}
		if seg.Offset != w.offset || seg.Length != w.length || seg.Transfer != tx {
			t.Errorf("seg %d = %+v, want offset=%d length=%d", w.id, seg, w.offset, w.length)
		}
		if err := seg.Validate(); err != nil {
			t.Errorf("seg %d Validate failed: %v", w.id, err)
		}
	}
	if _, err := plan.Segment(tx, 3); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("out-of-range index should fail, got %v", err)
	}
}

func TestSegmentPlanATV15ZeroLength(t *testing.T) {
	// ATV-15: zero-length file produces 0 segments and empty SHA-256.
	plan, err := NewSegmentPlan(0, DefaultSegmentSize)
	if err != nil {
		t.Fatalf("NewSegmentPlan(0) failed: %v", err)
	}
	if !plan.EmptyFile || plan.SegmentCount != 0 || plan.EmptySHA256 != EmptyFileSHA256 {
		t.Fatalf("unexpected empty plan: %+v", plan)
	}
	if _, err := plan.Segment("tx_empty", 0); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("segment 0 of empty file must fail, got %v", err)
	}
}

func TestSegmentPlanBoundariesAndLimits(t *testing.T) {
	// Exact boundary: 2 MiB with 1 MiB segments -> 2 full segments.
	exact, err := NewSegmentPlan(2*DefaultSegmentSize, DefaultSegmentSize)
	if err != nil || exact.SegmentCount != 2 {
		t.Fatalf("exact boundary plan = %+v, %v", exact, err)
	}
	s1, err := exact.Segment("tx_exact", 1)
	if err != nil || s1.Offset != DefaultSegmentSize || s1.Length != DefaultSegmentSize {
		t.Fatalf("exact last segment = %+v, %v", s1, err)
	}

	// 16 GiB at 1 MiB -> 16,384 contiguous segments with zero gaps/overlaps.
	big, err := NewSegmentPlan(MaxFileSize, DefaultSegmentSize)
	if err != nil || big.SegmentCount != 16384 {
		t.Fatalf("16 GiB plan = %+v, %v", big, err)
	}
	var expectedOffset int64
	for i := 0; i < big.SegmentCount; i++ {
		seg, err := big.Segment("tx_big", domain.SegmentID(i))
		if err != nil {
			t.Fatalf("big.Segment(%d) failed: %v", i, err)
		}
		if seg.Offset != expectedOffset {
			t.Fatalf("gap/overlap at %d: got %d, want %d", i, seg.Offset, expectedOffset)
		}
		expectedOffset += seg.Length
	}
	if expectedOffset != MaxFileSize {
		t.Fatalf("covered %d bytes, want %d", expectedOffset, MaxFileSize)
	}

	// Segment count cap: 65,536 passes (4 GiB / 64 KiB); +1 byte fails.
	atCap, err := NewSegmentPlan(int64(MaxSegmentCount)*MinSegmentSize, MinSegmentSize)
	if err != nil || atCap.SegmentCount != MaxSegmentCount {
		t.Fatalf("atCap plan = %+v, %v", atCap, err)
	}
	if _, err := NewSegmentPlan(int64(MaxSegmentCount)*MinSegmentSize+1, MinSegmentSize); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("exceeding MaxSegmentCount must fail, got %v", err)
	}

	// Invalid inputs.
	bad := []struct {
		name      string
		totalSize int64
		segSize   int64
	}{
		{"negative size", -1, DefaultSegmentSize},
		{"above MaxFileSize", MaxFileSize + 1, MaxSegmentSize},
		{"seg below min", 1024, MinSegmentSize - 1},
		{"seg above max", 1024, MaxSegmentSize + 1},
	}
	for _, tc := range bad {
		if _, err := NewSegmentPlan(tc.totalSize, tc.segSize); !errors.Is(err, domain.ErrInvalidConfig) {
			t.Errorf("%s: expected ErrInvalidConfig, got %v", tc.name, err)
		}
	}

	// Uninitialized plan & invalid txID.
	if _, err := (SegmentPlan{}).Segment("tx_ok", 0); err == nil {
		t.Error("uninitialized plan must fail")
	}
	if _, err := exact.Segment("", 0); err == nil {
		t.Error("empty transfer ID must fail")
	}
}

func TestCheckOffsetBounds(t *testing.T) {
	if !CheckOffsetBounds(0, 1024, 1024) || !CheckOffsetBounds(512, 512, 1024) {
		t.Error("valid bounds rejected")
	}
	if CheckOffsetBounds(-1, 10, 100) || CheckOffsetBounds(0, 0, 100) || CheckOffsetBounds(90, 20, 100) {
		t.Error("invalid bounds accepted")
	}
	if CheckOffsetBounds(math.MaxInt64-5, 10, math.MaxInt64) {
		t.Error("overflowing bounds accepted")
	}
}

func FuzzCheckOffsetBounds(f *testing.F) {
	f.Add(int64(0), int64(1024), int64(2048))
	f.Add(int64(math.MaxInt64), int64(1), int64(math.MaxInt64))
	f.Add(int64(-5), int64(10), int64(100))

	f.Fuzz(func(t *testing.T, offset, length, total int64) {
		if CheckOffsetBounds(offset, length, total) {
			if offset < 0 || length <= 0 || total < 0 || offset > total || length > total-offset {
				t.Fatalf("CheckOffsetBounds(%d,%d,%d) returned true unsafely", offset, length, total)
			}
		}
	})
}
