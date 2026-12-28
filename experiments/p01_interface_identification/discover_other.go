//go:build !windows

package main

import "errors"

// ErrUnsupportedPlatform is returned when native Windows discovery is invoked on a non-Windows OS.
var ErrUnsupportedPlatform = errors.New("native Windows IP Helper discovery is only supported on windows")

func discoverNativeAdapters() ([]NativeAdapterRecord, []string, bool, error) {
	return nil, []string{ErrUnsupportedPlatform.Error()}, false, nil
}
