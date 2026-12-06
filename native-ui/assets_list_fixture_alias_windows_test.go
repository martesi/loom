//go:build windows

package nativeui

import (
	"fmt"
	"os"
	"os/exec"
)

func createRepositoryPathAlias(target, alias string) error {
	symlinkErr := os.Symlink(target, alias)
	if symlinkErr == nil {
		return nil
	}

	output, junctionErr := exec.Command("cmd", "/c", "mklink", "/J", alias, target).CombinedOutput()
	if junctionErr != nil {
		return fmt.Errorf("create symlink: %v; create junction: %w (%s)", symlinkErr, junctionErr, output)
	}
	return nil
}
