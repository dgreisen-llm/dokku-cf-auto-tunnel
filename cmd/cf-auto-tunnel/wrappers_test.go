package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func Test_wrappers_where_shellcheck_run_expect_no_warnings_on_all_files(t *testing.T) {
	if _, err := exec.LookPath("shellcheck"); err != nil {
		t.Skip("shellcheck not installed")
	}
	root := repoPluginRoot(t)
	var files []string
	files = append(files, filepath.Join(root, "commands"), filepath.Join(root, "libexec", "cf-auto-tunnel-run"))
	for _, sub := range []string{"subcommands", "triggers"} {
		entries, err := os.ReadDir(filepath.Join(root, sub))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !e.IsDir() {
				files = append(files, filepath.Join(root, sub, e.Name()))
			}
		}
	}
	cmd := exec.Command("shellcheck", files...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("shellcheck: %v\n%s", err, out)
	}
}

func Test_wrapper_commands_where_invoked_with_args_expect_binary_called_with_those_args_appended(t *testing.T) {
	got := runPluginWrapper(t, "commands", "extra", "arg")
	if len(got) != 2 || got[0] != "extra" || got[1] != "arg" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_subcommand_set_where_invoked_expect_binary_called_with_cf_auto_tunnel_set_subcommand_and_args(t *testing.T) {
	got := runPluginWrapper(t, filepath.Join("subcommands", "set"), "myapp", "public")
	if len(got) < 3 || got[0] != "set" || got[1] != "myapp" || got[2] != "public" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_subcommand_set_where_dokku_passes_plugin_colon_command_expect_colon_token_stripped_from_binary_argv(t *testing.T) {
	got := runPluginWrapper(t, filepath.Join("subcommands", "set"), "cf-auto-tunnel:set", "myapp", "public")
	if len(got) < 3 || got[0] != "set" || got[1] != "myapp" || got[2] != "public" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_libexec_where_dokku_passes_plugin_colon_command_expect_colon_token_stripped_from_binary_argv(t *testing.T) {
	root, record := setupTestPlugin(t)
	libexec := filepath.Join(root, "libexec", "cf-auto-tunnel-run")
	cmd := exec.Command(libexec, "set", "cf-auto-tunnel:set", "myapp", "private")
	cmd.Env = append(os.Environ(), "CF_AUTO_TUNNEL_RECORD="+record)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("libexec: %v\n%s", err, out)
	}
	got := readRecordedArgv(t, record)
	if len(got) < 3 || got[0] != "set" || got[1] != "myapp" || got[2] != "private" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_subcommand_report_where_invoked_expect_binary_called_with_cf_auto_tunnel_report_subcommand_and_args(t *testing.T) {
	got := runPluginWrapper(t, filepath.Join("subcommands", "report"), "myapp")
	if len(got) < 2 || got[0] != "report" || got[1] != "myapp" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_subcommand_reconcile_where_invoked_expect_binary_called_with_cf_auto_tunnel_reconcile_subcommand_and_args(t *testing.T) {
	got := runPluginWrapper(t, filepath.Join("subcommands", "reconcile"))
	if len(got) < 1 || got[0] != "reconcile" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_subcommand_config_where_invoked_expect_binary_called_with_cf_auto_tunnel_config_subcommand_and_args(t *testing.T) {
	got := runPluginWrapper(t, filepath.Join("subcommands", "config"), "get", "TUNNEL_ID")
	if len(got) < 3 || got[0] != "config" || got[1] != "get" || got[2] != "TUNNEL_ID" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_trigger_post_create_where_invoked_expect_binary_called_with_internal_trigger_post_create_and_args(t *testing.T) {
	got := runPluginWrapper(t, filepath.Join("triggers", "post-create"), "myapp")
	if len(got) < 3 || got[0] != "internal-trigger" || got[1] != "post-create" || got[2] != "myapp" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_trigger_post_domains_update_where_invoked_expect_binary_called_with_internal_trigger_post_domains_update_and_args(t *testing.T) {
	got := runPluginWrapper(t, filepath.Join("triggers", "post-domains-update"), "myapp")
	if len(got) < 3 || got[0] != "internal-trigger" || got[1] != "post-domains-update" || got[2] != "myapp" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_trigger_post_delete_where_invoked_expect_binary_called_with_internal_trigger_post_delete_and_args(t *testing.T) {
	got := runPluginWrapper(t, filepath.Join("triggers", "post-delete"), "myapp")
	if len(got) < 3 || got[0] != "internal-trigger" || got[1] != "post-delete" || got[2] != "myapp" {
		t.Fatalf("argv=%v", got)
	}
}

func repoPluginRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "plugin", "cf-auto-tunnel")
}

func setupTestPlugin(t *testing.T) (pluginRoot, recordFile string) {
	t.Helper()
	src := repoPluginRoot(t)
	pluginRoot = t.TempDir()
	cmd := exec.Command("cp", "-a", src+"/.", pluginRoot)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cp plugin tree: %v\n%s", err, out)
	}
	recordFile = filepath.Join(t.TempDir(), "recorded.argv")
	if err := os.MkdirAll(filepath.Join(pluginRoot, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	fakeBin := filepath.Join(pluginRoot, "bin", "cf-auto-tunnel")
	recorder := "#!/usr/bin/env bash\nset -euo pipefail\nprintf '%s\\0' \"$@\" > \"${CF_AUTO_TUNNEL_RECORD:?}\"\n"
	if err := os.WriteFile(fakeBin, []byte(recorder), 0o755); err != nil {
		t.Fatal(err)
	}
	return pluginRoot, recordFile
}

func runPluginWrapper(t *testing.T, relPath string, args ...string) []string {
	t.Helper()
	pluginRoot, recordFile := setupTestPlugin(t)
	script := filepath.Join(pluginRoot, relPath)
	cmd := exec.Command(script, args...)
	cmd.Env = append(os.Environ(), "CF_AUTO_TUNNEL_RECORD="+recordFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run %s: %v\n%s", relPath, err, out)
	}
	return readRecordedArgv(t, recordFile)
}

func readRecordedArgv(t *testing.T, recordFile string) []string {
	t.Helper()
	b, err := os.ReadFile(recordFile)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.TrimSuffix(string(b), "\x00")
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\x00")
}
