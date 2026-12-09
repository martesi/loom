//go:build !linux && !darwin && !windows

package store

import (
	"errors"
	"os"
)

func renameMoveEntry(_ *os.Root, _ string, _ *os.Root, _, _ string) error {
	return errors.ErrUnsupported
}
