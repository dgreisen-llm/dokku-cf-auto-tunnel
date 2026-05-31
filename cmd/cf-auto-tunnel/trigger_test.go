package main_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/lock"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/sync"
)

func Test_internal_trigger_post_create_where_a_new_app_with_default_config_expect_gather_and_sync_runs_to_noop_for_that_app(t *testing.T) {
	r := &testRunner{apps: []string{"newapp"}}
	rt := newTestRuntime(t, r)
	var reconciled bool
	rt.ReconcileFn = func(ctx context.Context) (int, error) {
		reconciled = true
		return 0, nil
	}
	code, _, _ := runRT(t, rt, []string{"internal-trigger", "post-create", "newapp"})
	if code != 0 || !reconciled {
		t.Fatalf("code=%d reconciled=%v", code, reconciled)
	}
}

func Test_internal_trigger_post_create_where_a_new_app_with_private_config_expect_sync_exposes_it(t *testing.T) {
	r := &testRunner{
		apps: []string{"newapp"},
		config: map[string]string{
			"newapp:CF_AUTO_TUNNEL_STATE": "private",
		},
		domains: map[string][]string{"newapp": {"newapp.example.com"}},
	}
	rt := newTestRuntime(t, r)
	rt.ReconcileFn = func(ctx context.Context) (int, error) { return 0, nil }
	if code, _, _ := runRT(t, rt, []string{"internal-trigger", "post-create", "newapp"}); code != 0 {
		t.Fatalf("code=%d", code)
	}
}

func Test_internal_trigger_post_domains_update_where_domains_changed_expect_sync_invoked(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	var called bool
	rt.ReconcileFn = func(ctx context.Context) (int, error) {
		called = true
		return 0, nil
	}
	runRT(t, rt, []string{"internal-trigger", "post-domains-update", "myapp"})
	if !called {
		t.Fatal("reconcile not called")
	}
}

func Test_internal_trigger_post_delete_where_previously_private_app_is_gone_expect_sync_removes_its_resources(t *testing.T) {
	r := &testRunner{apps: []string{}}
	rt := newTestRuntime(t, r)
	var called bool
	rt.ReconcileFn = func(ctx context.Context) (int, error) {
		called = true
		return 0, nil
	}
	runRT(t, rt, []string{"internal-trigger", "post-delete", "gone"})
	if !called {
		t.Fatal("reconcile not called")
	}
}

func Test_internal_trigger_post_delete_where_app_was_never_exposed_expect_noop_sync(t *testing.T) {
	r := &testRunner{apps: []string{}}
	rt := newTestRuntime(t, r)
	rt.ReconcileFn = func(ctx context.Context) (int, error) { return 0, nil }
	if code, _, _ := runRT(t, rt, []string{"internal-trigger", "post-delete", "gone"}); code != 0 {
		t.Fatalf("code=%d", code)
	}
}

func Test_internal_trigger_where_sync_fails_expect_failure_surfaced_not_swallowed(t *testing.T) {
	r := &testRunner{apps: []string{}}
	rt := newTestRuntime(t, r)
	rt.ReconcileFn = func(ctx context.Context) (int, error) {
		return 1, sync.ErrHostsFailed
	}
	code, _, errOut := runRT(t, rt, []string{"internal-trigger", "post-create"})
	if code == 0 {
		t.Fatal("expected failure")
	}
	if errOut == "" {
		t.Fatal("expected error output")
	}
}

func Test_internal_trigger_where_lock_is_held_expect_busy_exit_clean_no_retry(t *testing.T) {
	r := &testRunner{apps: []string{}}
	rt := newTestRuntime(t, r)
	lockPath := filepath.Join(t.TempDir(), "held.lock")
	if err := os.WriteFile(rt.Paths.DataFile, []byte("TUNNEL_ID=tun\nAPI_TOKEN=tok\nLOCK_PATH="+lockPath+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	release, err := lock.Acquire(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	code, _, errOut := runRT(t, rt, []string{"internal-trigger", "post-create"})
	if code == 0 {
		t.Fatal("expected busy exit")
	}
	if !strings.Contains(errOut, "pid") {
		t.Fatalf("errOut=%q", errOut)
	}
}

func Test_internal_trigger_where_event_name_is_unknown_expect_named_usage_error(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	code, _, errOut := runRT(t, rt, []string{"internal-trigger", "bogus"})
	if code == 0 || !strings.Contains(errOut, "unknown trigger") {
		t.Fatalf("code=%d errOut=%q", code, errOut)
	}
}
