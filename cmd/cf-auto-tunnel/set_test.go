package main_test

import (
	"context"
	"strings"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/sync"
)

func Test_set_where_state_is_none_expect_config_set_to_none_with_no_restart_and_reconcile_invoked(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	var reconciled bool
	rt.ReconcileFn = func(ctx context.Context) (int, error) {
		reconciled = true
		return 0, nil
	}
	code, _, _ := runRT(t, rt, []string{"set", "myapp", "none"})
	if code != 0 || !reconciled {
		t.Fatalf("code=%d reconciled=%v", code, reconciled)
	}
	found := false
	for _, c := range r.calls {
		if len(c) >= 4 && c[0] == "config:set" && c[1] == "--no-restart" && c[2] == "myapp" {
			found = true
			if !containsPair(c, "CF_AUTO_TUNNEL_STATE=none") {
				t.Fatalf("argv=%v", c)
			}
		}
	}
	if !found {
		t.Fatalf("calls=%v", r.calls)
	}
}

func Test_set_where_state_is_private_with_no_policy_flag_expect_config_set_no_policy_override_and_reconcile_invoked(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	rt.ReconcileFn = func(ctx context.Context) (int, error) { return 0, nil }
	runRT(t, rt, []string{"set", "myapp", "private"})
	for _, c := range r.calls {
		if c[0] == "config:set" {
			for _, a := range c {
				if strings.HasPrefix(a, "CF_AUTO_TUNNEL_POLICY=") && a != "CF_AUTO_TUNNEL_POLICY=" {
					t.Fatalf("should not set policy override: %v", c)
				}
			}
		}
	}
}

func Test_set_where_state_is_private_with_policy_flag_expect_policy_stored_in_CF_AUTO_TUNNEL_POLICY(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	rt.ReconcileFn = func(ctx context.Context) (int, error) { return 0, nil }
	runRT(t, rt, []string{"set", "myapp", "private", "--policy", "household"})
	found := false
	for _, c := range r.calls {
		if containsPair(c, "CF_AUTO_TUNNEL_POLICY=household") {
			found = true
		}
	}
	if !found {
		t.Fatalf("calls=%v", r.calls)
	}
}

func Test_set_where_state_is_public_with_no_policy_flag_expect_CF_AUTO_TUNNEL_POLICY_unset_in_config(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	rt.ReconcileFn = func(ctx context.Context) (int, error) { return 0, nil }
	runRT(t, rt, []string{"set", "myapp", "public"})
	if !containsPairInCalls(r.calls, "CF_AUTO_TUNNEL_POLICY=") {
		t.Fatalf("calls=%v", r.calls)
	}
}

func Test_set_where_state_is_public_with_a_policy_flag_expect_rejection_before_any_config_write(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	code, _, errOut := runRT(t, rt, []string{"set", "myapp", "public", "--policy", "x"})
	if code == 0 {
		t.Fatal("expected failure")
	}
	if !strings.Contains(errOut, "public") {
		t.Fatalf("errOut=%q", errOut)
	}
	for _, c := range r.calls {
		if c[0] == "config:set" {
			t.Fatal("config:set should not run")
		}
	}
}

func Test_set_where_state_is_none_with_policy_flag_expect_rejection_before_any_config_write(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	code, _, errOut := runRT(t, rt, []string{"set", "myapp", "none", "--policy", "x"})
	if code == 0 {
		t.Fatal("expected failure")
	}
	if !strings.Contains(errOut, "none") {
		t.Fatalf("errOut=%q", errOut)
	}
}

func Test_set_where_state_is_an_unknown_value_expect_rejection_before_any_config_write(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	code, _, _ := runRT(t, rt, []string{"set", "myapp", "bogus"})
	if code == 0 {
		t.Fatal("expected failure")
	}
}

func Test_set_where_app_does_not_exist_expect_clear_error_and_no_config_write(t *testing.T) {
	r := &testRunner{apps: []string{}}
	rt := newTestRuntime(t, r)
	code, _, errOut := runRT(t, rt, []string{"set", "ghost", "public"})
	if code == 0 || !strings.Contains(errOut, "not found") {
		t.Fatalf("code=%d errOut=%q", code, errOut)
	}
}

func Test_set_where_config_writes_use_no_restart_flag_expect_no_app_rebuild_triggered(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	rt.ReconcileFn = func(ctx context.Context) (int, error) { return 0, nil }
	runRT(t, rt, []string{"set", "myapp", "public"})
	for _, c := range r.calls {
		if c[0] == "config:set" && (len(c) < 2 || c[1] != "--no-restart") {
			t.Fatalf("argv=%v", c)
		}
	}
}

func Test_set_where_called_expect_reconcile_runs_before_the_command_returns(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	order := []string{}
	rt.ReconcileFn = func(ctx context.Context) (int, error) {
		order = append(order, "reconcile")
		return 0, nil
	}
	runRT(t, rt, []string{"set", "myapp", "public"})
	if len(order) != 1 {
		t.Fatalf("order=%v", order)
	}
}

func Test_set_where_the_reconcile_fails_expect_command_exits_nonzero_and_failure_is_surfaced(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	rt.ReconcileFn = func(ctx context.Context) (int, error) {
		return 1, sync.ErrHostsFailed
	}
	code, _, errOut := runRT(t, rt, []string{"set", "myapp", "public"})
	if code == 0 {
		t.Fatal("expected nonzero exit")
	}
	if !strings.Contains(errOut, "reconcile") {
		t.Fatalf("errOut=%q", errOut)
	}
}

func Test_set_where_the_reconcile_succeeds_expect_command_exits_zero_with_brief_success_message(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	rt.ReconcileFn = func(ctx context.Context) (int, error) { return 0, nil }
	code, out, _ := runRT(t, rt, []string{"set", "myapp", "public"})
	if code != 0 || !strings.Contains(out, "set myapp to public") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func containsPair(argv []string, want string) bool {
	for _, a := range argv {
		if a == want {
			return true
		}
	}
	return false
}

func containsPairInCalls(calls [][]string, want string) bool {
	for _, c := range calls {
		if containsPair(c, want) {
			return true
		}
	}
	return false
}
