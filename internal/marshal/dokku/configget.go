package dokku

import (
	"context"
	"errors"
	"os/exec"
)

// ConfigGet returns dokku config:get for app/key, treating a missing key as empty.
func ConfigGet(ctx context.Context, r Runner, app, key string) (string, error) {
	out, err := r.Run(ctx, "config:get", app, key)
	if err == nil {
		return out, nil
	}
	if isDokkuExitCode(err, 1) {
		return "", nil
	}
	return "", err
}

func isDokkuExitCode(err error, code int) bool {
	for err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == code {
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}
