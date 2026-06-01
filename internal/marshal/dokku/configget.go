package dokku

import (
	"context"
	"errors"
	"os/exec"
)

// ConfigGet returns dokku config:get for app/key, treating exit 1 as unset.
// Used for CF_AUTO_TUNNEL_STATE where Dokku 0.38 returns exit 1 when the key
// is absent (the common none/default case). Transient dokku failures may also
// exit 1; see README operational notes.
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

func configGetOptional(ctx context.Context, r Runner, app, key string) (string, error) {
	return ConfigGet(ctx, r, app, key)
}

func isDokkuExitCode(err error, code int) bool {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == code {
		return true
	}
	return false
}
