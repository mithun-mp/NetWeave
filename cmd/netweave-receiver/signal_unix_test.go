//go:build unix

package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// syncBuffer wraps bytes.Buffer with a mutex so the test can poll stdout safely under -race
// while exec.Cmd copies child process output concurrently.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestGracefulSignalShutdownUnix(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "netweave-receiver")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build receiver binary: %v (%s)", err, string(out))
	}

	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			dataDir := filepath.Join(t.TempDir(), "data")
			cmd := exec.Command(bin, "--run", "--data-dir", dataDir)
			var out, errBuf syncBuffer
			cmd.Stdout = &out
			cmd.Stderr = &errBuf
			if err := cmd.Start(); err != nil {
				t.Fatalf("start receiver: %v", err)
			}

			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if strings.Contains(out.String(), "backend lifecycle running") {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if !strings.Contains(out.String(), "backend lifecycle running") {
				_ = cmd.Process.Kill()
				t.Fatalf("receiver did not reach running state; stdout=%q stderr=%q", out.String(), errBuf.String())
			}

			if err := cmd.Process.Signal(sig); err != nil {
				_ = cmd.Process.Kill()
				t.Fatalf("signal %s failed: %v", sig, err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatalf("expected clean exit 0 on %s, got %v (stderr=%q)", sig, err, errBuf.String())
			}
			if !strings.Contains(out.String(), "graceful shutdown complete") {
				t.Fatalf("missing graceful shutdown log: %q", out.String())
			}

			dbPath := filepath.Join(dataDir, "netweave-receiver.db")
			check := exec.Command(bin, "--check-db", "--db-path", dbPath)
			if cOut, err := check.CombinedOutput(); err != nil {
				t.Fatalf("check-db after %s failed: %v (%s)", sig, err, string(cOut))
			}
		})
	}
}
