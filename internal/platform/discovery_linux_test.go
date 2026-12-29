//go:build linux

package platform

import (
	"context"
	"testing"
	"time"
)

func TestLinuxNativeDiscoveryLive(t *testing.T) {
	d := NewDiscoverer()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := d.Discover(ctx)
	if err != nil {
		t.Fatalf("Linux Discover failed: %v", err)
	}
	if len(res.Interfaces) == 0 {
		t.Fatal("expected at least loopback interface on Linux")
	}
	hasLoopback := false
	for _, iface := range res.Interfaces {
		if iface.PreliminaryType == TypeHintLoopback {
			hasLoopback = true
			if iface.EffectiveMTU == nil || *iface.EffectiveMTU == 0 {
				t.Errorf("loopback interface missing normalized MTU: raw=%d", iface.RawMTU)
			}
		}
	}
	if !hasLoopback {
		t.Error("expected loopback interface hint on Linux")
	}
	sum := res.RedactedSummary()
	t.Logf("Linux live discovery PASS: count=%d status=%s warnings=%d", sum.Count, sum.Status, len(sum.Warnings))
}
