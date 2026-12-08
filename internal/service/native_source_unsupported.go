//go:build !unix && !windows

package service

import (
	"errors"
	"os"
)

func openNativeSourceDescriptor(*os.Root, string) (*os.File, error) {
	return nil, errors.ErrUnsupported
}
