//go:build linux || windows

package service

import (
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestLightboxRenditionSingleFrameGIFShowsOriginalWithoutAnimation(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "still.gif")
	fill := color.RGBA{B: 233, A: 255}
	bounds := image.Rect(0, 0, 4800, 720)
	source := image.NewPaletted(bounds, color.Palette{fill})
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err, closeErr := gif.Encode(file, source, nil), file.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("encode test still: %v / %v", err, closeErr)
	}
	repo, err := store.Bootstrap(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("catalog still: %d / %v", len(rows), err)
	}
	row := rows[0]
	info, err := os.Stat(row.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	revision := previewRevision(row.FilePath, info.Size(), info.ModTime(), row.SourceRevision)
	cache, err := previewCacheName(row.ID, 640, revision)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo.Path, cache), previewFixture(t), 0600); err != nil {
		t.Fatal(err)
	}
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { <-session.Close() })
	got, err := session.LookupLightboxRendition(t.Context(), PreviewRequest{ImageID: row.ID, Tier: 640},
		row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds() != bounds || got.Animation != nil ||
		color.RGBAModel.Convert(got.Image.At(600, 350)).(color.RGBA) != fill {
		size := image.Point{}
		if got.Image != nil {
			size = got.Image.Bounds().Size()
		}
		t.Fatalf("user-selected GIF bitmap=%v, outcome=%v, err=%v; want original %v", size, got.Outcome, err, bounds.Size())
	}
}
