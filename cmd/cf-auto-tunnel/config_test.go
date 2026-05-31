package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/pluginconfig"
)

func Test_config_set_where_key_is_unset_in_both_sources_expect_value_written_to_store(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	code, out, _ := runRT(t, rt, []string{"config", "set", "ACCOUNT_ID", "acct-99"})
	if code != 0 || !strings.Contains(out, "set ACCOUNT_ID") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	res, err := pluginconfig.GetKey(rt.Paths, pluginconfig.KeyAccountID)
	if err != nil || res.Value != "acct-99" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func Test_config_set_where_key_already_in_file_source_expect_rejection_naming_the_conflicting_source(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	code, _, errOut := runRT(t, rt, []string{"config", "set", "TUNNEL_ID", "other"})
	if code == 0 || !strings.Contains(errOut, "both") && !strings.Contains(errOut, "file") {
		t.Fatalf("code=%d errOut=%q", code, errOut)
	}
}

func Test_config_set_where_key_already_in_store_expect_overwrite_with_clear_confirmation(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	runRT(t, rt, []string{"config", "set", "ACCOUNT_ID", "first"})
	code, out, _ := runRT(t, rt, []string{"config", "set", "ACCOUNT_ID", "second"})
	if code != 0 || !strings.Contains(out, "overwrote") {
		t.Fatalf("out=%q", out)
	}
}

func Test_config_set_where_key_is_unknown_expect_named_error_listing_known_keys(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	code, _, errOut := runRT(t, rt, []string{"config", "set", "NOPE", "x"})
	if code == 0 || !strings.Contains(errOut, "known keys") {
		t.Fatalf("errOut=%q", errOut)
	}
}

func Test_config_set_where_value_is_empty_expect_rejection(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	code, _, errOut := runRT(t, rt, []string{"config", "set", "ACCOUNT_ID", ""})
	if code == 0 || !strings.Contains(errOut, "empty") {
		t.Fatalf("code=%d errOut=%q", code, errOut)
	}
}

func Test_config_get_where_set_in_store_expect_value_printed(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	runRT(t, rt, []string{"config", "set", "ACCOUNT_ID", "from-store"})
	code, out, _ := runRT(t, rt, []string{"config", "get", "ACCOUNT_ID"})
	if code != 0 || !strings.Contains(out, "from-store") {
		t.Fatalf("out=%q", out)
	}
}

func Test_config_get_where_set_in_file_expect_value_printed_with_source_indication(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	code, out, _ := runRT(t, rt, []string{"config", "get", "TUNNEL_ID"})
	if code != 0 || !strings.Contains(out, "source: file") {
		t.Fatalf("out=%q", out)
	}
}

func Test_config_get_where_token_key_expect_value_redacted_in_output(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	code, out, _ := runRT(t, rt, []string{"config", "get", "API_TOKEN"})
	if code != 0 || !strings.Contains(out, "<redacted>") || strings.Contains(out, "test-token") {
		t.Fatalf("out=%q", out)
	}
}

func Test_config_get_where_unset_expect_friendly_not_set_message(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	code, out, _ := runRT(t, rt, []string{"config", "get", "ACCOUNT_ID"})
	if code != 0 || !strings.Contains(out, "not set") {
		t.Fatalf("out=%q", out)
	}
}

func Test_config_unset_where_set_in_store_expect_removed(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	runRT(t, rt, []string{"config", "set", "ACCOUNT_ID", "gone"})
	runRT(t, rt, []string{"config", "unset", "ACCOUNT_ID"})
	res, _ := pluginconfig.GetKey(rt.Paths, pluginconfig.KeyAccountID)
	if res.Source != pluginconfig.SourceUnset {
		t.Fatalf("source=%v", res.Source)
	}
}

func Test_config_unset_where_set_in_file_only_expect_friendly_message_naming_file_source(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	code, out, _ := runRT(t, rt, []string{"config", "unset", "TUNNEL_ID"})
	if code != 0 || !strings.Contains(out, "config file") {
		t.Fatalf("out=%q", out)
	}
}

func Test_config_list_where_called_expect_every_key_listed_with_source_and_redacted_token(t *testing.T) {
	rt := newTestRuntime(t, &testRunner{})
	code, out, _ := runRT(t, rt, []string{"config"})
	if code != 0 || !strings.Contains(out, "API_TOKEN") || !strings.Contains(out, "<redacted>") {
		t.Fatalf("out=%q", out)
	}
}

func Test_config_list_where_file_mode_is_not_0600_expect_loud_refusal_naming_the_offending_mode(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "config")
	_ = os.WriteFile(file, []byte("TUNNEL_ID=x\nAPI_TOKEN=t\n"), 0o644)
	rt := newTestRuntime(t, &testRunner{})
	rt.Paths.DataFile = file
	rt.Paths.StoreDir = filepath.Join(root, "store")
	code, _, errOut := runRT(t, rt, []string{"config"})
	if code == 0 || !strings.Contains(errOut, "0600") && !strings.Contains(errOut, "mode") {
		t.Fatalf("errOut=%q", errOut)
	}
}
