//go:build !linux

package main

import (
	"strings"
	"testing"
)

func TestSnapshotFilesystemFeaturesReportUnsupportedPlatform(t *testing.T) {
	err := stageSyntheticSnapshot([]string{"--output", t.TempDir() + "/snapshot"})
	if err == nil || !strings.Contains(err.Error(), "supported only on Linux") {
		t.Fatalf("synthetic staging error=%v, want explicit unsupported-platform error", err)
	}
}
