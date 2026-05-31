package dokku

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Runner runs dokku CLI commands (production uses os/exec; tests inject a fake).
type Runner interface {
	Run(ctx context.Context, args ...string) (stdout string, err error)
}

// ExecRunner invokes the dokku binary on PATH.
type ExecRunner struct{}

// Run executes dokku with the given arguments.
func (ExecRunner) Run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "dokku", args...)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("dokku %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}
