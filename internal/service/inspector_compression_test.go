//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/media"
)

func TestInspectorCompressionRejectsOriginalChangedDuringEncode(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replace bool
	}{{"copy", false}, {"replace", true}} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.replace && !InspectorReplacementSupported() {
				t.Skip("guarded replacement is Windows-only")
			}
			testInspectorCompressionRejectsChangedSource(t, tc.replace)
		})
	}
}

func testInspectorCompressionRejectsChangedSource(t *testing.T, replace bool) {
	t.Helper()
	repoPath, asset := lightboxExportFixture(t)
	original, err := os.ReadFile(asset.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(asset.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	encoded := false
	ids, err := compressInspectorMedia(t.Context(), repoPath, asset, MediaTranscodeRequest{TargetExt: ".jpg"}, replace,
		func(_ context.Context, staged, output string, _ media.TranscodeOptions) error {
			data, err := os.ReadFile(staged)
			if err != nil || !bytes.Equal(data, original) {
				t.Fatalf("encoder did not receive the verified copy: %v", err)
			}
			// Change the same file without a rescan, size change, or new timestamp.
			if err := os.WriteFile(asset.FilePath, bytes.Repeat([]byte{'x'}, len(original)), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(asset.FilePath, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			encoded = true
			var compressed bytes.Buffer
			if err := jpeg.Encode(&compressed, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
				t.Fatal(err)
			}
			return os.WriteFile(output, compressed.Bytes(), 0o600)
		})
	if !encoded || len(ids) != 0 || !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("compression accepted changed physical source: encoded=%v ids=%v err=%v", encoded, ids, err)
	}
	if _, err := os.Stat(filepath.Join(repoPath, "original.jpg")); !os.IsNotExist(err) {
		t.Fatalf("changed source left an imported file: %v", err)
	}
	rows, listErr := (&LibraryService{}).ListImages(repoPath, LibraryQuery{})
	if listErr != nil || len(rows) != 1 || rows[0].ID != asset.ID || rows[0].SourceRevision != asset.SourceRevision ||
		rows[0].SourceFingerprint != asset.SourceFingerprint {
		t.Fatalf("validation changed the registered source or created another asset: %v / %v", rows, listErr)
	}
}
