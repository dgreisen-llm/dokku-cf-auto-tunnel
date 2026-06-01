package dokku_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/marshal/dokku"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/marshal/dokkutest"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/payload"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/pluginconfig"
)

const testDefaultPolicy = "pol-default-uuid"

type fakeRunner struct {
	apps    []string
	config  map[string]string // "app:KEY" -> value
	domains map[string][]string
	fail    map[string]error // command prefix -> error
	calls   [][]string
}

func (f *fakeRunner) Run(ctx context.Context, args ...string) (string, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	key := strings.Join(args, " ")
	if err := f.fail[key]; err != nil {
		return "", err
	}
	if len(args) == 0 {
		return "", fmt.Errorf("empty argv")
	}
	switch args[0] {
	case "apps:list":
		return strings.Join(f.apps, "\n"), nil
	case "config:get":
		if len(args) != 3 {
			return "", fmt.Errorf("config:get argv")
		}
		k := args[1] + ":" + args[2]
		v, ok := f.config[k]
		if !ok {
			return "", dokkutest.ExitError(1)
		}
		return v, nil
	case "domains:report":
		if len(args) != 3 || args[2] != "--domains-app-vhosts" {
			return "", fmt.Errorf("domains:report argv: want --domains-app-vhosts, got %v", args)
		}
		app := args[1]
		d := f.domains[app]
		return strings.Join(d, " "), nil
	default:
		return "", fmt.Errorf("unexpected dokku %v", args)
	}
}

func testPaths(t *testing.T, extraFile string) pluginconfig.Paths {
	t.Helper()
	root := t.TempDir()
	file := filepath.Join(root, "config")
	content := `TUNNEL_ID=tun-test
API_TOKEN=test-token
DEFAULT_POLICY_UUID=` + testDefaultPolicy + `
`
	if extraFile != "" {
		content = extraFile
	}
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return pluginconfig.Paths{
		DataFile: file,
		StoreDir: filepath.Join(root, "store"),
	}
}

func gather(t *testing.T, r *fakeRunner, paths pluginconfig.Paths) payload.DesiredSet {
	t.Helper()
	ds, err := dokku.Gather(context.Background(), r, dokku.GatherOptions{Paths: paths})
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	return ds
}

func Test_Gather_where_three_apps_have_states_expect_all_three_in_the_DesiredSet(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"a", "b", "c"},
		config: map[string]string{
			"a:CF_AUTO_TUNNEL_STATE":  "private",
			"a:CF_AUTO_TUNNEL_POLICY": testDefaultPolicy,
			"b:CF_AUTO_TUNNEL_STATE":  "public",
			"c:CF_AUTO_TUNNEL_STATE":  "private",
			"c:CF_AUTO_TUNNEL_POLICY": testDefaultPolicy,
		},
		domains: map[string][]string{
			"a": {"a.example.com"},
			"b": {"b.example.com"},
			"c": {"c.example.com"},
		},
	}
	ds := gather(t, r, paths)
	if len(ds.Entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(ds.Entries))
	}
}

func Test_Gather_where_an_app_has_no_state_config_expect_it_filtered_out_as_none(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"skip", "keep"},
		config: map[string]string{
			"keep:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{
			"keep": {"keep.example.com"},
		},
	}
	ds := gather(t, r, paths)
	if len(ds.Entries) != 1 || ds.Entries[0].Hostname != "keep.example.com" {
		t.Fatalf("entries = %+v", ds.Entries)
	}
}

func Test_Gather_where_an_app_is_private_expect_its_hostname_and_policy_in_the_entry(t *testing.T) {
	const pol = "pol-app-uuid"
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE":  "private",
			"myapp:CF_AUTO_TUNNEL_POLICY": pol,
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	ds := gather(t, r, paths)
	if len(ds.Entries) != 1 {
		t.Fatalf("entries = %+v", ds.Entries)
	}
	e := ds.Entries[0]
	if e.Hostname != "myapp.example.com" || e.State != payload.StatePrivate || e.Policy != pol {
		t.Fatalf("entry = %+v", e)
	}
}

func Test_Gather_where_an_app_is_private_with_no_policy_override_expect_default_policy_substituted(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "private",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	ds := gather(t, r, paths)
	if ds.Entries[0].Policy != testDefaultPolicy {
		t.Fatalf("Policy = %q, want default %q", ds.Entries[0].Policy, testDefaultPolicy)
	}
}

func Test_Gather_where_an_app_is_private_with_no_policy_and_no_default_expect_named_error(t *testing.T) {
	paths := testPaths(t, `TUNNEL_ID=tun-test
API_TOKEN=test-token
`)
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "private",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	_, err := dokku.Gather(context.Background(), r, dokku.GatherOptions{Paths: paths})
	if !errors.Is(err, dokku.ErrPrivateNoDefaultPolicy) {
		t.Fatalf("err = %v", err)
	}
}

func Test_Gather_where_an_app_is_public_with_a_policy_set_expect_named_error(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE":  "public",
			"myapp:CF_AUTO_TUNNEL_POLICY": "pol-1",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	_, err := dokku.Gather(context.Background(), r, dokku.GatherOptions{Paths: paths})
	if !errors.Is(err, dokku.ErrAppPublicWithPolicy) {
		t.Fatalf("err = %v", err)
	}
}

func Test_Gather_where_dokku_domains_is_empty_and_no_host_override_expect_named_gather_error(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {}},
	}
	_, err := dokku.Gather(context.Background(), r, dokku.GatherOptions{Paths: paths})
	if !errors.Is(err, dokku.ErrAppNoHostname) {
		t.Fatalf("err = %v", err)
	}
}

func Test_Gather_where_an_app_has_multiple_dokku_domains_and_no_host_override_expect_only_the_first_domain_emitted(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {"first.example.com", "second.example.com"}},
	}
	ds := gather(t, r, paths)
	if len(ds.Entries) != 1 || ds.Entries[0].Hostname != "first.example.com" {
		t.Fatalf("entries = %+v", ds.Entries)
	}
}

func Test_Gather_where_an_app_sets_host_override_to_a_single_hostname_expect_that_hostname_only(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
			"myapp:CF_AUTO_TUNNEL_HOST":  "custom.example.com",
		},
		domains: map[string][]string{"myapp": {"ignored.example.com"}},
	}
	ds := gather(t, r, paths)
	if len(ds.Entries) != 1 || ds.Entries[0].Hostname != "custom.example.com" {
		t.Fatalf("entries = %+v", ds.Entries)
	}
}

func Test_Gather_where_an_app_sets_host_override_to_comma_separated_list_expect_one_entry_per_host_sharing_state_and_policy(t *testing.T) {
	const pol = "pol-multi"
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE":  "private",
			"myapp:CF_AUTO_TUNNEL_POLICY": pol,
			"myapp:CF_AUTO_TUNNEL_HOST":   "a.example.com,b.example.com",
		},
	}
	ds := gather(t, r, paths)
	if len(ds.Entries) != 2 {
		t.Fatalf("entries = %+v", ds.Entries)
	}
	for _, e := range ds.Entries {
		if e.Policy != pol || e.Note != "from app myapp" || e.State != payload.StatePrivate {
			t.Fatalf("entry = %+v", e)
		}
	}
}

func Test_Gather_where_host_override_has_surrounding_whitespace_expect_hostnames_trimmed(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
			"myapp:CF_AUTO_TUNNEL_HOST":  "  a.example.com , b.example.com  ",
		},
	}
	ds := gather(t, r, paths)
	hosts := []string{ds.Entries[0].Hostname, ds.Entries[1].Hostname}
	if hosts[0] != "a.example.com" || hosts[1] != "b.example.com" {
		t.Fatalf("hosts = %v", hosts)
	}
}

func Test_Gather_where_two_apps_claim_the_same_hostname_expect_named_error_listing_both_sources(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"one", "two"},
		config: map[string]string{
			"one:CF_AUTO_TUNNEL_STATE": "public",
			"two:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{
			"one": {"dup.example.com"},
			"two": {"dup.example.com"},
		},
	}
	_, err := dokku.Gather(context.Background(), r, dokku.GatherOptions{Paths: paths})
	if !errors.Is(err, payload.ErrDuplicateHostname) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "from app one") || !strings.Contains(err.Error(), "from app two") {
		t.Fatalf("err = %v", err)
	}
}

func Test_Gather_where_no_apps_exist_expect_empty_DesiredSet(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{apps: nil}
	ds := gather(t, r, paths)
	if len(ds.Entries) != 0 {
		t.Fatalf("entries = %+v", ds.Entries)
	}
}

func Test_Gather_where_state_has_an_invalid_value_expect_named_error_naming_the_offending_app(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"bad"},
		config: map[string]string{
			"bad:CF_AUTO_TUNNEL_STATE": "exposed",
		},
	}
	_, err := dokku.Gather(context.Background(), r, dokku.GatherOptions{Paths: paths})
	if !errors.Is(err, dokku.ErrAppInvalidState) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "bad") {
		t.Fatalf("err = %v", err)
	}
}

func Test_Gather_where_dokku_apps_list_fails_expect_framework_error(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		fail: map[string]error{"apps:list": fmt.Errorf("dokku unavailable")},
	}
	_, err := dokku.Gather(context.Background(), r, dokku.GatherOptions{Paths: paths})
	if err == nil || !strings.Contains(err.Error(), "dokku unavailable") {
		t.Fatalf("err = %v", err)
	}
}

func Test_Gather_where_optional_config_keys_are_absent_with_dokku_exit_1_expect_gather_succeeds(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	ds := gather(t, r, paths)
	if len(ds.Entries) != 1 || ds.Entries[0].Hostname != "myapp.example.com" {
		t.Fatalf("entries = %+v", ds.Entries)
	}
}

func Test_Gather_where_domains_report_is_requested_expect_domains_app_vhosts_flag(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	gather(t, r, paths)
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

func Test_Gather_where_LocalService_is_set_to_dokku_nginx_default_expect_http_localhost_80_on_each_entry(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	ds := gather(t, r, paths)
	if ds.Entries[0].LocalService != "http://localhost:80" {
		t.Fatalf("LocalService = %q", ds.Entries[0].LocalService)
	}
}
