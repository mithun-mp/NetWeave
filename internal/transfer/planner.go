package transfer

import (
	"fmt"
	"math"

	"netweave.local/netweave/internal/domain"
)

const (
	// DefaultSegmentSize is the frozen provisional MVP segment size (1 MiB, binary).
	DefaultSegmentSize int64 = 1 << 20
	// MinSegmentSize is the minimum allowed segment size (64 KiB, binary).
	MinSegmentSize int64 = 64 << 10
	// MaxSegmentSize is the maximum allowed segment size (4 MiB, binary).
	MaxSegmentSize int64 = 4 << 20
	// MaxFileSize is the MVP maximum supported transfer file size (16 GiB, binary).
	MaxFileSize int64 = 16 << 30
	// MaxSegmentCount bounds bitmap/metadata memory (65,536 segments -> 8 KiB resume bitmap).
	MaxSegmentCount int = 65536
	// EmptyFileSHA256 is the SHA-256 digest of zero bytes (ATV-15).
	EmptyFileSHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// SegmentPlan holds validated, immutable parameters for deterministic O(1) segment indexing.
// Descriptors are generated on demand so planning a 16 GiB file uses constant memory.
type SegmentPlan struct {
	TotalSize    int64
	SegmentSize  int64
	SegmentCount int
	EmptyFile    bool
	EmptySHA256  string
}

// NewSegmentPlan validates file/segment bounds using overflow-safe arithmetic.
// Zero-length files succeed with SegmentCount=0, EmptyFile=true, and EmptyFileSHA256 (ATV-15).
func NewSegmentPlan(totalSize, segSize int64) (SegmentPlan, error) {
	if totalSize < 0 {
		return SegmentPlan{}, domain.NewError(domain.ErrInvalidConfig, "NEGATIVE_FILE_SIZE", "total file size must be >= 0", nil)
	}
	if totalSize > MaxFileSize {
		return SegmentPlan{}, domain.NewError(domain.ErrInvalidConfig, "FILE_TOO_LARGE",
			fmt.Sprintf("total file size exceeds MVP limit of %d bytes", MaxFileSize), nil)
	}
	if segSize < MinSegmentSize || segSize > MaxSegmentSize {
		return SegmentPlan{}, domain.NewError(domain.ErrInvalidConfig, "INVALID_SEG_SIZE",
			fmt.Sprintf("segment size must be between %d and %d bytes", MinSegmentSize, MaxSegmentSize), nil)
	}

	if totalSize == 0 {
		return SegmentPlan{
			TotalSize:    0,
			SegmentSize:  segSize,
			SegmentCount: 0,
			EmptyFile:    true,
			EmptySHA256:  EmptyFileSHA256,
		}, nil
	}

	// Overflow-safe ceiling division: (totalSize-1)/segSize + 1 avoids totalSize+segSize overflow.
	count64 := (totalSize-1)/segSize + 1
	if count64 > int64(MaxSegmentCount) {
		return SegmentPlan{}, domain.NewError(domain.ErrInvalidConfig, "TOO_MANY_SEGMENTS",
			fmt.Sprintf("segment count %d exceeds limit %d", count64, MaxSegmentCount), nil)
	}

	return SegmentPlan{
		TotalSize:    totalSize,
		SegmentSize:  segSize,
		SegmentCount: int(count64),
	}, nil
}

// Segment returns the descriptor for zero-based index in O(1) time without allocating a slice.
// The SHA256 field is left empty until the sender streams and hashes the source bytes.
func (p SegmentPlan) Segment(txID domain.TransferID, index domain.SegmentID) (domain.SegmentDescriptor, error) {
	if err := txID.Validate(); err != nil {
		return domain.SegmentDescriptor{}, err
	}
	if p.SegmentSize < MinSegmentSize || p.SegmentSize > MaxSegmentSize || p.SegmentCount < 0 {
		return domain.SegmentDescriptor{}, domain.NewError(domain.ErrInvalidConfig, "INVALID_PLAN", "segment plan is not initialized", nil)
	}
	if int64(index) >= int64(p.SegmentCount) {
		return domain.SegmentDescriptor{}, domain.NewError(domain.ErrInvalidConfig, "INVALID_SEG_INDEX",
			fmt.Sprintf("segment index %d out of range 0..%d", index, p.SegmentCount-1), nil)
	}
	// Overflow guard before multiplying index * SegmentSize.
	if int64(index) > math.MaxInt64/p.SegmentSize {
		return domain.SegmentDescriptor{}, domain.NewError(domain.ErrInvalidConfig, "OFFSET_OVERFLOW", "segment offset overflows int64", nil)
	}
	offset := int64(index) * p.SegmentSize
	if offset >= p.TotalSize {
		return domain.SegmentDescriptor{}, domain.NewError(domain.ErrInvalidConfig, "OFFSET_OUT_OF_RANGE", "segment offset exceeds total file size", nil)
	}
	remaining := p.TotalSize - offset
	length := p.SegmentSize
	if remaining < length {
		length = remaining
	}
	return domain.SegmentDescriptor{
		Transfer: txID,
		ID:       index,
		Offset:   offset,
		Length:   length,
	}, nil
}

// CheckOffsetBounds reports whether [offset, offset+length) lies strictly within [0, totalSize)
// without risking signed int64 overflow.
func CheckOffsetBounds(offset, length, totalSize int64) bool {
	if offset < 0 || length <= 0 || totalSize < 0 {
		return false
	}
	if offset > math.MaxInt64-length {
		return false
	}
	return offset+length <= totalSize
}
