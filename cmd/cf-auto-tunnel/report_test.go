package main_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func Test_report_where_app_is_none_expect_none_reported(t *testing.T) {
	r := &testRunner{apps: []string{"myapp"}}
	rt := newTestRuntime(t, r)
	code, out, _ := runRT(t, rt, []string{"report", "myapp"})
	if code != 0 || !strings.Contains(out, "state: none") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func Test_report_where_app_is_private_expect_private_and_attached_policy_reported(t *testing.T) {
	r := &testRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE":  "private",
			"myapp:CF_AUTO_TUNNEL_POLICY": "pol-1",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	rt := newTestRuntime(t, r)
	code, out, _ := runRT(t, rt, []string{"report", "myapp"})
	if code != 0 || !strings.Contains(out, "state: private") || !strings.Contains(out, "policy: pol-1") {
		t.Fatalf("out=%q", out)
	}
}

func Test_report_where_app_is_public_expect_public_reported(t *testing.T) {
	r := &testRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	rt := newTestRuntime(t, r)
	code, out, _ := runRT(t, rt, []string{"report", "myapp"})
	if code != 0 || !strings.Contains(out, "state: public") {
		t.Fatalf("out=%q", out)
	}
}

func Test_report_where_app_has_multiple_hosts_expect_all_hosts_listed(t *testing.T) {
	r := &testRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
			"myapp:CF_AUTO_TUNNEL_HOST":  "a.example.com,b.example.com",
		},
	}
	rt := newTestRuntime(t, r)
	code, out, _ := runRT(t, rt, []string{"report", "myapp"})
	if code != 0 || !strings.Contains(out, "a.example.com") || !strings.Contains(out, "b.example.com") {
		t.Fatalf("out=%q", out)
	}
}

func Test_report_where_app_does_not_exist_expect_clear_error(t *testing.T) {
	r := &testRunner{apps: []string{"other"}}
	rt := newTestRuntime(t, r)
	code, _, errOut := runRT(t, rt, []string{"report", "missing"})
	if code == 0 || !strings.Contains(errOut, "not found") {
		t.Fatalf("code=%d errOut=%q", code, errOut)
	}
}

func Test_report_where_no_app_argument_expect_table_listing_every_app(t *testing.T) {
	r := &testRunner{
		apps: []string{"a", "b"},
		config: map[string]string{
			"a:CF_AUTO_TUNNEL_STATE": "none",
			"b:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"b": {"b.example.com"}},
	}
	rt := newTestRuntime(t, r)
	code, out, _ := runRT(t, rt, []string{"report"})
	if code != 0 || !strings.Contains(out, "a\t") || !strings.Contains(out, "b\t") {
		t.Fatalf("out=%q", out)
	}
}

func Test_report_where_no_apps_exist_expect_friendly_empty_message(t *testing.T) {
	r := &testRunner{apps: nil}
	rt := newTestRuntime(t, r)
	code, out, _ := runRT(t, rt, []string{"report"})
	if code != 0 || !strings.Contains(out, "no apps") {
		t.Fatalf("out=%q", out)
	}
}

func Test_report_where_optional_policy_and_host_keys_are_absent_with_dokku_exit_1_expect_report_succeeds(t *testing.T) {
	r := &testRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {"forgejo.example.com"}},
	}
	rt := newTestRuntime(t, r)
	code, out, errOut := runRT(t, rt, []string{"report", "myapp"})
	if code != 0 {
		t.Fatalf("code=%d errOut=%q", code, errOut)
	}
	if !strings.Contains(out, "state: public") || !strings.Contains(out, "forgejo.example.com") {
		t.Fatalf("out=%q", out)
	}
}

func Test_report_where_resolving_hosts_expect_domains_app_vhosts_flag(t *testing.T) {
	r := &testRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	rt := newTestRuntime(t, r)
	code, _, errOut := runRT(t, rt, []string{"report", "myapp"})
	if code != 0 {
		t.Fatalf("code=%d errOut=%q", code, errOut)
	}
	var saw bool
	for _, call := range r.calls {
		if len(call) >= 1 && call[0] == "domains:report" {
			saw = true
			if len(call) != 3 || call[2] != "--domains-app-vhosts" {
				t.Fatalf("domains:report call = %v", call)
			}
		}
	}
	if !saw {
		t.Fatal("domains:report was not invoked")
	}
}

func Test_report_where_format_json_flag_set_expect_machine_readable_output(t *testing.T) {
	r := &testRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	rt := newTestRuntime(t, r)
	code, out, _ := runRT(t, rt, []string{"report", "myapp", "--format=json"})
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	var rep map[string]any
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("json: %v out=%q", err, out)
	}
}
