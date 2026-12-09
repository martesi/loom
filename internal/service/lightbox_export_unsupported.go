//go:build !linux && !windows

package service

import "os"

func publishLightboxExport(*os.File, *os.File, string) error {
	return ErrLightboxExportPath
}
