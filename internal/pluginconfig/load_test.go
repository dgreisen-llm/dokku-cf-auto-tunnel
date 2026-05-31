package pluginconfig_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/pluginconfig"
)

func testPaths(t *testing.T) (pluginconfig.Paths, string, string) {
	t.Helper()
	root := t.TempDir()
	return pluginconfig.Paths{
			DataFile: filepath.Join(root, "config"),
			StoreDir: filepath.Join(root, "store"),
		},
		filepath.Join(root, "config"),
		filepath.Join(root, "store")
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	// Apply mode explicitly: umask on CI/dev machines can mask bits set only via WriteFile.
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func writeStoreKey(t *testing.T, storeDir, key, value string) {
	t.Helper()
	if err := os.MkdirAll(storeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(storeDir, key), []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fullFileContent() string {
	return `TUNNEL_ID=tun-1
ACCOUNT_ID=acct-1
DEFAULT_POLICY_UUID=pol-1
API_TOKEN=secret-token
LOCK_PATH=/custom/lock
`
}

func Test_load_plugin_config_where_all_in_file_expect_all_values(t *testing.T) {
	paths, file, _ := testPaths(t)
	writeFile(t, file, fullFileContent(), 0o600)
	cfg, err := pluginconfig.Load(paths)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.TunnelID != "tun-1" || cfg.AccountID != "acct-1" || cfg.DefaultPolicyUUID != "pol-1" || cfg.APIToken != "secret-token" || cfg.LockPath != "/custom/lock" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func Test_load_plugin_config_where_all_in_dokku_store_expect_all_values(t *testing.T) {
	paths, _, store := testPaths(t)
	writeStoreKey(t, store, pluginconfig.KeyTunnelID, "tun-2")
	writeStoreKey(t, store, pluginconfig.KeyAccountID, "acct-2")
	writeStoreKey(t, store, pluginconfig.KeyDefaultPolicyUUID, "pol-2")
	writeStoreKey(t, store, pluginconfig.KeyAPIToken, "tok-2")
	writeStoreKey(t, store, pluginconfig.KeyLockPath, "/store/lock")
	cfg, err := pluginconfig.Load(paths)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.TunnelID != "tun-2" || cfg.LockPath != "/store/lock" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func Test_load_plugin_config_where_mix_of_sources_per_key_expect_all_values(t *testing.T) {
	paths, file, store := testPaths(t)
	writeFile(t, file, "TUNNEL_ID=from-file\nAPI_TOKEN=file-tok\n", 0o600)
	writeStoreKey(t, store, pluginconfig.KeyAccountID, "from-store")
	cfg, err := pluginconfig.Load(paths)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.TunnelID != "from-file" || cfg.APIToken != "file-tok" || cfg.AccountID != "from-store" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func Test_load_plugin_config_where_a_key_set_in_both_sources_expect_named_error_listing_both(t *testing.T) {
	paths, file, store := testPaths(t)
	writeFile(t, file, "TUNNEL_ID=one\nAPI_TOKEN=tok\n", 0o600)
	writeStoreKey(t, store, pluginconfig.KeyTunnelID, "two")
	_, err := pluginconfig.Load(paths)
	if !errors.Is(err, pluginconfig.ErrKeyInBothSources) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), pluginconfig.KeyTunnelID) {
		t.Fatalf("err should name key: %v", err)
	}
}

func Test_load_plugin_config_where_required_key_in_neither_source_expect_named_error(t *testing.T) {
	paths, _, _ := testPaths(t)
	_, err := pluginconfig.Load(paths)
	if !errors.Is(err, pluginconfig.ErrRequiredKeyMissing) {
		t.Fatalf("err = %v", err)
	}
}

func Test_load_plugin_config_where_optional_key_in_neither_expect_default_or_empty(t *testing.T) {
	paths, file, _ := testPaths(t)
	writeFile(t, file, "TUNNEL_ID=t\nAPI_TOKEN=tok\n", 0o600)
	cfg, err := pluginconfig.Load(paths)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AccountID != "" || cfg.DefaultPolicyUUID != "" {
		t.Fatalf("optional fields should be empty: %+v", cfg)
	}
}

func Test_load_plugin_config_where_token_set_expect_token_absent_from_any_output(t *testing.T) {
	paths, file, _ := testPaths(t)
	writeFile(t, file, "TUNNEL_ID=t\nAPI_TOKEN=super-secret\n", 0o600)
	cfg, err := pluginconfig.Load(paths)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	out := cfg.RedactedSummary()
	if strings.Contains(out, "super-secret") {
		t.Fatalf("redacted output leaked token: %q", out)
	}
}

func Test_load_plugin_config_where_file_mode_is_0600_expect_ok(t *testing.T) {
	paths, file, _ := testPaths(t)
	writeFile(t, file, "TUNNEL_ID=t\nAPI_TOKEN=tok\n", 0o600)
	if _, err := pluginconfig.Load(paths); err != nil {
		t.Fatalf("Load: %v", err)
	}
}

func Test_load_plugin_config_where_file_is_world_readable_expect_refusal_with_clear_error(t *testing.T) {
	paths, file, _ := testPaths(t)
	writeFile(t, file, "TUNNEL_ID=t\nAPI_TOKEN=tok\n", 0o644)
	_, err := pluginconfig.Load(paths)
	if !errors.Is(err, pluginconfig.ErrInsecureConfigFileMode) {
		t.Fatalf("err = %v", err)
	}
}

func Test_load_plugin_config_where_file_is_group_readable_expect_refusal_with_clear_error(t *testing.T) {
	paths, file, _ := testPaths(t)
	writeFile(t, file, "TUNNEL_ID=t\nAPI_TOKEN=tok\n", 0o640)
	_, err := pluginconfig.Load(paths)
	if !errors.Is(err, pluginconfig.ErrInsecureConfigFileMode) {
		t.Fatalf("err = %v", err)
	}
}

func Test_load_plugin_config_where_file_has_extra_write_bits_expect_refusal_with_clear_error(t *testing.T) {
	paths, file, _ := testPaths(t)
	writeFile(t, file, "TUNNEL_ID=t\nAPI_TOKEN=tok\n", 0o622)
	_, err := pluginconfig.Load(paths)
	if !errors.Is(err, pluginconfig.ErrInsecureConfigFileMode) {
		t.Fatalf("err = %v", err)
	}
}

func Test_load_plugin_config_where_file_is_missing_but_store_has_everything_expect_ok(t *testing.T) {
	paths, _, store := testPaths(t)
	writeStoreKey(t, store, pluginconfig.KeyTunnelID, "t")
	writeStoreKey(t, store, pluginconfig.KeyAPIToken, "tok")
	if _, err := pluginconfig.Load(paths); err != nil {
		t.Fatalf("Load: %v", err)
	}
}

func Test_load_plugin_config_where_lock_path_unset_expect_default_var_run_cf_auto_tunnel_lock(t *testing.T) {
	paths, file, _ := testPaths(t)
	writeFile(t, file, "TUNNEL_ID=t\nAPI_TOKEN=tok\n", 0o600)
	cfg, err := pluginconfig.Load(paths)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LockPath != "/var/run/cf-auto-tunnel.lock" {
		t.Fatalf("LockPath = %q", cfg.LockPath)
	}
}

func Test_load_plugin_config_where_store_api_token_is_world_readable_expect_refusal(t *testing.T) {
	paths, _, store := testPaths(t)
	writeStoreKey(t, store, pluginconfig.KeyAPIToken, "secret")
	tokenPath := filepath.Join(store, pluginconfig.KeyAPIToken)
	if err := os.Chmod(tokenPath, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := pluginconfig.Load(paths)
	if !errors.Is(err, pluginconfig.ErrInsecureConfigFileMode) {
		t.Fatalf("err = %v", err)
	}
}

func Test_requiresRootOwnership_where_installed_data_file_expect_true(t *testing.T) {
	if !pluginconfig.RequiresRootOwnershipForTest(pluginconfig.DefaultPaths().DataFile) {
		t.Fatal("expected production data file path to require root ownership")
	}
}

func Test_requiresRootOwnership_where_temp_file_expect_false(t *testing.T) {
	if pluginconfig.RequiresRootOwnershipForTest(filepath.Join(t.TempDir(), "config")) {
		t.Fatal("temp config should not require root ownership check")
	}
}

func Test_load_plugin_config_where_file_is_malformed_expect_clear_parse_error(t *testing.T) {
	paths, file, _ := testPaths(t)
	writeFile(t, file, "not-a-valid-line\n", 0o600)
	_, err := pluginconfig.Load(paths)
	if !errors.Is(err, pluginconfig.ErrMalformedConfigFile) {
		t.Fatalf("err = %v", err)
	}
}
