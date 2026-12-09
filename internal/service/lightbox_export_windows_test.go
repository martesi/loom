package service

import "testing"

func TestSaveLightboxOriginalRejectsWindowsJunction(t *testing.T) {
	assertLightboxExportRejectsRedirectedParent(t, previewJunction)
}
