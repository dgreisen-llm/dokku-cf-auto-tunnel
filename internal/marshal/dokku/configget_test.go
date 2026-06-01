package dokku_test

import (
	"context"
	"fmt"
	"os/exec"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/marshal/dokku"
)

func dokkuExitErr(code int) error {
	cmd := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code))
	if err := cmd.Run(); err != nil {
		return err
	}
	return fmt.Errorf("expected exit %d", code)
}

type exitOneOnMissingRunner struct {
	config map[string]string
}

func (r exitOneOnMissingRunner) Run(ctx context.Context, args ...string) (string, error) {
	if len(args) == 3 && args[0] == "config:get" {
		if _, ok := r.config[args[1]+":"+args[2]]; !ok {
			return "", dokkuExitErr(1)
		}
		return r.config[args[1]+":"+args[2]], nil
	}
	return "", fmt.Errorf("unexpected dokku %v", args)
}

func Test_ConfigGet_where_dokku_returns_exit_1_expect_empty_string(t *testing.T) {
	r := exitOneOnMissingRunner{config: map[string]string{
		"myapp:CF_AUTO_TUNNEL_STATE": "public",
	}}
	got, err := dokku.ConfigGet(context.Background(), r, "myapp", "CF_AUTO_TUNNEL_POLICY")
	if err != nil {
		t.Fatalf("ConfigGet: %v", err)
	}
	if got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
