package main_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cfat "github.com/dgreisen-llm/dokku-cf-auto-tunnel/cmd/cf-auto-tunnel"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/marshal/dokku"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/marshal/dokkutest"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/pluginconfig"
)

// testRunner is a dokku fake shared by cmd tests.
type testRunner struct {
	apps    []string
	config  map[string]string
	domains map[string][]string
	calls   [][]string
	fail    map[string]error
}

func (r *testRunner) Run(ctx context.Context, args ...string) (string, error) {
	r.calls = append(r.calls, append([]string(nil), args...))
	key := strings.Join(args, " ")
	if err := r.fail[key]; err != nil {
		return "", err
	}
	if len(args) == 0 {
		return "", fmt.Errorf("empty")
	}
	switch args[0] {
	case "apps:list":
		return strings.Join(r.apps, "\n"), nil
	case "config:get":
		k := args[1] + ":" + args[2]
		if v, ok := r.config[k]; ok {
			return v, nil
		}
		return "", dokkutest.ExitError(1)
	case "config:set":
		return "", nil
	case "domains:report":
		if len(args) != 3 || args[2] != "--domains-app-vhosts" {
			return "", fmt.Errorf("domains:report: want --domains-app-vhosts, got %v", args)
		}
		d := r.domains[args[1]]
		return strings.Join(d, " "), nil
	default:
		return "", fmt.Errorf("unexpected %v", args)
	}
}

func testPluginPaths(t *testing.T) pluginconfig.Paths {
	t.Helper()
	root := t.TempDir()
	file := filepath.Join(root, "config")
	lock := filepath.Join(root, "cf-auto-tunnel.lock")
	content := "TUNNEL_ID=tun-test\nAPI_TOKEN=test-token\nDEFAULT_POLICY_UUID=pol-default\nLOCK_PATH=" + lock + "\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return pluginconfig.Paths{
		DataFile: file,
		StoreDir: filepath.Join(root, "store"),
	}
}

func newTestRuntime(t *testing.T, r *testRunner) *cfat.Runtime {
	t.Helper()
	rt := cfat.NewRuntime()
	rt.Runner = r
	rt.Paths = testPluginPaths(t)
	return rt
}

func runRT(t *testing.T, rt *cfat.Runtime, args []string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	rt.Out = &out
	rt.ErrOut = &errOut
	code := rt.Run(args)
	return code, out.String(), errOut.String()
}

var _ dokku.Runner = (*testRunner)(nil)
