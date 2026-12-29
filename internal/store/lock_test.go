package store

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"netweave.local/netweave/internal/domain"
)

// TestLockHelperProcess runs inside a child subprocess spawned by TestCrossProcessDBOwnership.
func TestLockHelperProcess(t *testing.T) {
	if os.Getenv("NETWEAVE_LOCK_HELPER") != "1" {
		return
	}
	dbPath := os.Getenv("NETWEAVE_LOCK_DB")
	role := Role(os.Getenv("NETWEAVE_LOCK_ROLE"))
	hold := os.Getenv("NETWEAVE_LOCK_HOLD") == "1"

	st, err := Open(context.Background(), Options{
		Role:            role,
		DBPath:          dbPath,
		CreateIfMissing: true,
	})
	if err != nil {
		if errors.Is(err, domain.ErrResourceExhausted) {
			fmt.Fprintln(os.Stdout, "LOCKED")
			os.Exit(10)
		}
		fmt.Fprintf(os.Stderr, "helper open error: %v\n", err)
		os.Exit(11)
	}
	fmt.Fprintln(os.Stdout, "ACQUIRED")
	if hold {
		// Block until killed or stdin closed.
		buf := make([]byte, 1)
		_, _ = os.Stdin.Read(buf)
	}
	_ = st.Close(context.Background())
	os.Exit(0)
}

func TestCrossProcessDBOwnership(t *testing.T) {
	dir := t.TempDir()
	deskDB := filepath.Join(dir, "netweave-desktop.db")
	recvDB := filepath.Join(dir, "netweave-receiver.db")

	spawn := func(dbPath string, role Role, hold bool) (*exec.Cmd, io.WriteCloser, *bufio.Reader, error) {
		cmd := exec.Command(os.Args[0], "-test.run=TestLockHelperProcess")
		cmd.Env = append(os.Environ(),
			"NETWEAVE_LOCK_HELPER=1",
			"NETWEAVE_LOCK_DB="+dbPath,
			"NETWEAVE_LOCK_ROLE="+string(role),
			fmt.Sprintf("NETWEAVE_LOCK_HOLD=%d", boolInt(hold)),
		)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return nil, nil, nil, err
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			_ = stdin.Close()
			return nil, nil, nil, err
		}
		if err := cmd.Start(); err != nil {
			_ = stdin.Close()
			return nil, nil, nil, err
		}
		return cmd, stdin, bufio.NewReader(stdout), nil
	}

	// 1. Subprocess A acquires desktop DB lock and holds it (until stdin closed or killed).
	cmdA, inA, outA, err := spawn(deskDB, RoleDesktop, true)
	if err != nil {
		t.Fatalf("spawn A: %v", err)
	}
	lineA, err := outA.ReadString('\n')
	if err != nil || lineA != "ACQUIRED\n" {
		_ = inA.Close()
		_ = cmdA.Process.Kill()
		t.Fatalf("expected A ACQUIRED, got %q (%v)", lineA, err)
	}

	// 2. Subprocess B attempting same desktop DB MUST be rejected with DB_LOCKED (exit 10).
	cmdB, inB, outB, err := spawn(deskDB, RoleDesktop, false)
	if err != nil {
		_ = inA.Close()
		_ = cmdA.Process.Kill()
		t.Fatalf("spawn B: %v", err)
	}
	_ = inB.Close()
	lineB, _ := outB.ReadString('\n')
	errB := cmdB.Wait()
	var exitB *exec.ExitError
	if !errors.As(errB, &exitB) || exitB.ExitCode() != 10 || lineB != "LOCKED\n" {
		_ = inA.Close()
		_ = cmdA.Process.Kill()
		t.Fatalf("expected B rejected LOCKED/exit=10, got %q err=%v", lineB, errB)
	}

	// 3. Separate receiver DB can be owned independently and simultaneously!
	cmdR, inR, outR, err := spawn(recvDB, RoleReceiver, false)
	if err != nil {
		_ = inA.Close()
		_ = cmdA.Process.Kill()
		t.Fatalf("spawn R: %v", err)
	}
	_ = inR.Close()
	lineR, _ := outR.ReadString('\n')
	if err := cmdR.Wait(); err != nil || lineR != "ACQUIRED\n" {
		_ = inA.Close()
		_ = cmdA.Process.Kill()
		t.Fatalf("independent receiver DB failed: %q err=%v", lineR, err)
	}

	// 4. Normal exit releases lock cleanly -> Subprocess N succeeds.
	_ = inA.Close()
	if err := cmdA.Wait(); err != nil {
		t.Fatalf("A normal exit failed: %v", err)
	}
	cmdN, inN, outN, err := spawn(deskDB, RoleDesktop, true)
	if err != nil {
		t.Fatalf("spawn N: %v", err)
	}
	lineN, err := outN.ReadString('\n')
	if err != nil || lineN != "ACQUIRED\n" {
		_ = inN.Close()
		_ = cmdN.Process.Kill()
		t.Fatalf("expected N ACQUIRED after normal exit, got %q (%v)", lineN, err)
	}

	// 5. Forcefully terminate N -> OS automatically releases lock (no permanent stale lock!).
	if err := cmdN.Process.Kill(); err != nil {
		t.Fatalf("kill N: %v", err)
	}
	_ = inN.Close()
	_ = cmdN.Wait()
	time.Sleep(50 * time.Millisecond)

	// 6. Subprocess C immediately acquires lock after N's forced kill!
	cmdC, inC, outC, err := spawn(deskDB, RoleDesktop, false)
	if err != nil {
		t.Fatalf("spawn C: %v", err)
	}
	_ = inC.Close()
	lineC, _ := outC.ReadString('\n')
	if err := cmdC.Wait(); err != nil || lineC != "ACQUIRED\n" {
		t.Fatalf("expected C to recover lock after kill, got %q err=%v", lineC, err)
	}

	// 6. Failed startup (corrupt DB) releases lock immediately.
	corrupt := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(corrupt, []byte("not sqlite"), 0o600); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	if _, err := Open(context.Background(), Options{Role: RoleDesktop, DBPath: corrupt, CreateIfMissing: false}); err == nil {
		t.Fatal("expected corrupt open failure")
	}
	// Lock must be free immediately after failed Open.
	fl, err := acquireFileLock(corrupt)
	if err != nil {
		t.Fatalf("lock remained held after failed Open: %v", err)
	}
	if err := fl.Release(); err != nil {
		t.Fatalf("release lock: %v", err)
	}
	// Idempotent second release.
	if err := fl.Release(); err != nil {
		t.Fatalf("second release failed: %v", err)
	}
}

func TestStoreCloseTimeoutThenRetryAndAliases(t *testing.T) {
	// LIFE-01: Blocked write causes short Close to return ErrTimeout while keeping lock held;
	// after unblocking, a subsequent Close completes cleanly and releases the lockfile.
	s, dbPath := openTestStore(t, RoleDesktop, "retry_close.db")
	block := make(chan struct{})
	started := make(chan struct{})
	doneWrite := make(chan error, 1)
	go func() {
		doneWrite <- s.ExecCritical(context.Background(), func(context.Context, *Tx) error {
			close(started)
			<-block
			return nil
		})
	}()
	<-started

	shortCtx, shortCancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer shortCancel()
	if err := s.Close(shortCtx); !errors.Is(err, domain.ErrTimeout) {
		close(block)
		t.Fatalf("expected ErrTimeout on blocked Close, got %v", err)
	}
	// Lock MUST still be held while blocked tx has not drained.
	if _, lockErr := acquireFileLock(dbPath); !errors.Is(lockErr, domain.ErrResourceExhausted) {
		close(block)
		t.Fatalf("lock was prematurely released during timed-out Close: %v", lockErr)
	}

	// Unblock tx and retry Close -> succeeds and releases lockfile.
	close(block)
	if err := <-doneWrite; err != nil {
		t.Fatalf("blocked write failed: %v", err)
	}
	if err := s.Close(context.Background()); err != nil {
		t.Fatalf("retry Close failed: %v", err)
	}
	fl, err := acquireFileLock(dbPath)
	if err != nil {
		t.Fatalf("lock not released after retry Close: %v", err)
	}
	_ = fl.Release()

	// LIFE-03: Alias normalization (dot segments, spaces, percent chars).
	dir := filepath.Join(t.TempDir(), "sub dir %20")
	p1, err := canonicalLockPath(filepath.Join(dir, "a", "..", "netweave.db"))
	if err != nil {
		t.Fatalf("canonicalLockPath p1: %v", err)
	}
	p2, err := canonicalLockPath(filepath.Join(dir, "netweave.db"))
	if err != nil {
		t.Fatalf("canonicalLockPath p2: %v", err)
	}
	if p1 != p2 {
		t.Fatalf("alias mismatch: %q != %q", p1, p2)
	}
}
