//go:build linux

package service

import (
	"os"
	"testing"
)

func TestSaveLightboxOriginalRejectsSymlinkParent(t *testing.T) {
	assertLightboxExportRejectsRedirectedParent(t, func(t *testing.T, link, target string) {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	})
}
