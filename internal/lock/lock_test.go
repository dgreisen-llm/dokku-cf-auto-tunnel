package lock_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/lock"
)

func Test_lock_where_no_lock_exists_expect_acquired_and_pid_written(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cf-auto-tunnel.lock")
	release, err := lock.Acquire(path)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer release()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	pid, err := strconv.Atoi(string(bytes.TrimSpace(b)))
	if err != nil || pid != os.Getpid() {
		t.Fatalf("lockfile pid = %d, want %d", pid, os.Getpid())
	}
}

func Test_lock_where_lock_is_held_by_a_live_process_expect_busy_exit_naming_the_holding_pid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cf-auto-tunnel.lock")
	release, err := lock.Acquire(path)
	if err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	defer release()
	_, err = lock.Acquire(path)
	var busy lock.ErrBusy
	if !errors.As(err, &busy) {
		t.Fatalf("second Acquire err = %v, want ErrBusy", err)
	}
	if busy.HoldingPID != os.Getpid() {
		t.Fatalf("HoldingPID = %d, want %d", busy.HoldingPID, os.Getpid())
	}
}

func Test_lock_where_held_then_released_expect_a_later_acquire_succeeds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cf-auto-tunnel.lock")
	release, err := lock.Acquire(path)
	if err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	release()
	if _, err := lock.Acquire(path); err != nil {
		t.Fatalf("second Acquire: %v", err)
	}
}

func Test_lock_where_two_acquires_race_expect_exactly_one_succeeds_and_the_other_reports_busy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "race.lock")
	holderReady := make(chan struct{})
	attemptDone := make(chan struct{})
	var holderErr error
	go func() {
		var release func()
		release, holderErr = lock.Acquire(path)
		close(holderReady)
		<-attemptDone
		if release != nil {
			release()
		}
	}()
	<-holderReady
	if holderErr != nil {
		t.Fatalf("holder Acquire: %v", holderErr)
	}
	var secondErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, secondErr = lock.Acquire(path)
	}()
	wg.Wait()
	close(attemptDone)
	var busy lock.ErrBusy
	if !errors.As(secondErr, &busy) {
		t.Fatalf("second Acquire err = %v, want ErrBusy", secondErr)
	}
}

func Test_lock_where_lockfile_directory_is_missing_expect_clear_error(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(blocker, "sub", "lock")
	_, err := lock.Acquire(path)
	if err == nil {
		t.Fatal("expected error when parent path is not a directory")
	}
}

func Test_lock_where_lockfile_is_unwritable_expect_clear_error(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "lock")
	_, err := lock.Acquire(path)
	if err == nil {
		t.Fatal("expected error opening lockfile in unwritable directory")
	}
}
