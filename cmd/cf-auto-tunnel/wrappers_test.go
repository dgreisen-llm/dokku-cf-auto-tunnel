package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const prodBinary = "/var/lib/dokku/plugins/available/dokku-cf-auto-tunnel/bin/cf-auto-tunnel"

func Test_wrappers_where_shellcheck_run_expect_no_warnings_on_all_files(t *testing.T) {
	if _, err := exec.LookPath("shellcheck"); err != nil {
		t.Skip("shellcheck not installed")
	}
	root := repoPluginRoot(t)
	var files []string
	files = append(files, filepath.Join(root, "commands"))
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
	got := runRewrittenWrapper(t, filepath.Join("commands"), "extra", "arg")
	if len(got) != 2 || got[0] != "extra" || got[1] != "arg" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_subcommand_set_where_invoked_expect_binary_called_with_cf_auto_tunnel_set_subcommand_and_args(t *testing.T) {
	got := runRewrittenWrapper(t, filepath.Join("subcommands", "set"), "myapp", "public")
	if len(got) < 2 || got[0] != "set" || got[1] != "myapp" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_subcommand_report_where_invoked_expect_binary_called_with_cf_auto_tunnel_report_subcommand_and_args(t *testing.T) {
	got := runRewrittenWrapper(t, filepath.Join("subcommands", "report"), "myapp")
	if len(got) < 2 || got[0] != "report" || got[1] != "myapp" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_subcommand_reconcile_where_invoked_expect_binary_called_with_cf_auto_tunnel_reconcile_subcommand_and_args(t *testing.T) {
	got := runRewrittenWrapper(t, filepath.Join("subcommands", "reconcile"))
	if len(got) < 1 || got[0] != "reconcile" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_subcommand_config_where_invoked_expect_binary_called_with_cf_auto_tunnel_config_subcommand_and_args(t *testing.T) {
	got := runRewrittenWrapper(t, filepath.Join("subcommands", "config"), "get", "TUNNEL_ID")
	if len(got) < 3 || got[0] != "config" || got[1] != "get" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_trigger_post_create_where_invoked_expect_binary_called_with_internal_trigger_post_create_and_args(t *testing.T) {
	got := runRewrittenWrapper(t, filepath.Join("triggers", "post-create"), "myapp")
	if len(got) < 3 || got[0] != "internal-trigger" || got[1] != "post-create" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_trigger_post_domains_update_where_invoked_expect_binary_called_with_internal_trigger_post_domains_update_and_args(t *testing.T) {
	got := runRewrittenWrapper(t, filepath.Join("triggers", "post-domains-update"), "myapp")
	if len(got) < 2 || got[0] != "internal-trigger" || got[1] != "post-domains-update" {
		t.Fatalf("argv=%v", got)
	}
}

func Test_wrapper_trigger_post_delete_where_invoked_expect_binary_called_with_internal_trigger_post_delete_and_args(t *testing.T) {
	got := runRewrittenWrapper(t, filepath.Join("triggers", "post-delete"), "myapp")
	if len(got) < 2 || got[0] != "internal-trigger" || got[1] != "post-delete" {
		t.Fatalf("argv=%v", got)
	}
}

func repoPluginRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "plugin", "dokku-cf-auto-tunnel")
}

func runRewrittenWrapper(t *testing.T, relPath string, args ...string) []string {
	t.Helper()
	root := repoPluginRoot(t)
	orig := filepath.Join(root, relPath)
	content, err := os.ReadFile(orig)
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	fakeBin := filepath.Join(binDir, "cf-auto-tunnel")
	recordFile := filepath.Join(binDir, "recorded.argv")
	recorder := "#!/usr/bin/env bash\nprintf '%s\\0' \"$@\" > \"" + recordFile + "\"\n"
	if err := os.WriteFile(fakeBin, []byte(recorder), 0o755); err != nil {
		t.Fatal(err)
	}
	rewritten := strings.Replace(string(content), prodBinary, fakeBin, 1)
	tmpScript := filepath.Join(t.TempDir(), filepath.Base(relPath))
	if err := os.WriteFile(tmpScript, []byte(rewritten), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(tmpScript, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run %s: %v\n%s", relPath, err, out)
	}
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
