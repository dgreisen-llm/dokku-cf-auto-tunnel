// Package dokkutest provides test-only helpers for dokku Runner fakes.
package dokkutest

import (
	"fmt"
	"os/exec"
)

// ExitError returns an error with the given subprocess exit code (for test fakes).
func ExitError(code int) error {
	cmd := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code))
	if err := cmd.Run(); err != nil {
		return err
	}
	return fmt.Errorf("expected exit %d", code)
}
