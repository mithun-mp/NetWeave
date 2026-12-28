//go:build windows

package main

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// TestFetchAdaptersAddressesRetry provides regression coverage for P01-F01.
func TestFetchAdaptersAddressesRetry(t *testing.T) {
	t.Run("immediate success", func(t *testing.T) {
		calls := 0
		buf, first, err := fetchAdaptersAddresses(func(f *windows.IpAdapterAddresses, s *uint32) error {
			calls++
			if f == nil || *s != 1024 {
				t.Fatalf("unexpected call args: f=%v s=%d", f, *s)
			}
			return nil
		}, 1024, 65536, 4)
		if err != nil || first == nil || len(buf) != 1024 || calls != 1 {
			t.Fatalf("got (len=%d, first=%v, err=%v, calls=%d)", len(buf), first, err, calls)
		}
	})

	t.Run("overflow followed by success", func(t *testing.T) {
		calls := 0
		buf, first, err := fetchAdaptersAddresses(func(f *windows.IpAdapterAddresses, s *uint32) error {
			calls++
			if calls == 1 {
				*s = 2048
				return windows.ERROR_BUFFER_OVERFLOW
			}
			if *s != 2048 {
				t.Fatalf("expected resized buffer 2048, got %d", *s)
			}
			return nil
		}, 1024, 65536, 4)
		if err != nil || first == nil || len(buf) != 2048 || calls != 2 {
			t.Fatalf("got (len=%d, first=%v, err=%v, calls=%d)", len(buf), first, err, calls)
		}
	})

	t.Run("overflow with zero suggested size doubles buffer", func(t *testing.T) {
		calls := 0
		buf, first, err := fetchAdaptersAddresses(func(f *windows.IpAdapterAddresses, s *uint32) error {
			calls++
			if calls == 1 {
				*s = 0
				return windows.ERROR_BUFFER_OVERFLOW
			}
			if *s != 2048 {
				t.Fatalf("expected doubled buffer 2048, got %d", *s)
			}
			return nil
		}, 1024, 65536, 4)
		if err != nil || first == nil || len(buf) != 2048 || calls != 2 {
			t.Fatalf("got (len=%d, first=%v, err=%v, calls=%d)", len(buf), first, err, calls)
		}
	})

	t.Run("retry exhaustion never returns pointer", func(t *testing.T) {
		calls := 0
		buf, first, err := fetchAdaptersAddresses(func(f *windows.IpAdapterAddresses, s *uint32) error {
			calls++
			*s = *s + 512
			return windows.ERROR_BUFFER_OVERFLOW
		}, 1024, 65536, 3)
		if err == nil || !strings.Contains(err.Error(), "exhausted 3 retries") {
			t.Fatalf("expected retry exhaustion error, got %v", err)
		}
		if first != nil || buf != nil {
			t.Fatalf("must never return buffer/pointer on exhaustion: buf=%v first=%v", buf != nil, first)
		}
		if calls != 3 {
			t.Fatalf("expected 3 attempts, got %d", calls)
		}
	})

	t.Run("buffer cap exceeded", func(t *testing.T) {
		calls := 0
		buf, first, err := fetchAdaptersAddresses(func(f *windows.IpAdapterAddresses, s *uint32) error {
			calls++
			*s = 100000
			return windows.ERROR_BUFFER_OVERFLOW
		}, 1024, 4096, 4)
		if err == nil || !strings.Contains(err.Error(), "exceeds safety cap") {
			t.Fatalf("expected safety cap error, got %v", err)
		}
		if first != nil || buf != nil || calls != 1 {
			t.Fatalf("unexpected state: buf=%v first=%v calls=%d", buf != nil, first, calls)
		}
	})

	t.Run("non-retryable error stops immediately", func(t *testing.T) {
		calls := 0
		buf, first, err := fetchAdaptersAddresses(func(f *windows.IpAdapterAddresses, s *uint32) error {
			calls++
			return windows.ERROR_ACCESS_DENIED
		}, 1024, 65536, 4)
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Fatalf("expected wrapped ERROR_ACCESS_DENIED, got %v", err)
		}
		if first != nil || buf != nil || calls != 1 {
			t.Fatalf("unexpected state: buf=%v first=%v calls=%d", buf != nil, first, calls)
		}
	})

	t.Run("overflow with non-growing size doubles buffer", func(t *testing.T) {
		calls := 0
		buf, first, err := fetchAdaptersAddresses(func(f *windows.IpAdapterAddresses, s *uint32) error {
			calls++
			if calls == 1 {
				// Return ERROR_BUFFER_OVERFLOW while leaving *s equal to len(buf).
				return windows.ERROR_BUFFER_OVERFLOW
			}
			if *s != 2048 {
				t.Fatalf("expected doubled buffer 2048, got %d", *s)
			}
			return nil
		}, 1024, 65536, 4)
		if err != nil || first == nil || len(buf) != 2048 || calls != 2 {
			t.Fatalf("got (len=%d, first=%v, err=%v, calls=%d)", len(buf), first, err, calls)
		}
	})

	t.Run("initial size smaller than struct header rejected", func(t *testing.T) {
		calls := 0
		buf, first, err := fetchAdaptersAddresses(func(f *windows.IpAdapterAddresses, s *uint32) error {
			calls++
			return nil
		}, 16, 65536, 4)
		if err == nil || !strings.Contains(err.Error(), "smaller than struct header") {
			t.Fatalf("expected struct header size error, got %v", err)
		}
		if first != nil || buf != nil || calls != 0 {
			t.Fatalf("unexpected state: buf=%v first=%v calls=%d", buf != nil, first, calls)
		}
	})

	t.Run("ERROR_NO_DATA returns empty nil result", func(t *testing.T) {
		buf, first, err := fetchAdaptersAddresses(func(f *windows.IpAdapterAddresses, s *uint32) error {
			return windows.ERROR_NO_DATA
		}, 1024, 65536, 4)
		if err != nil || first != nil || buf != nil {
			t.Fatalf("expected (nil, nil, nil), got (buf=%v, first=%v, err=%v)", buf != nil, first, err)
		}
	})
}
