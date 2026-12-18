//go:build linux || windows

package service

import (
	"encoding/binary"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestColdRenditionAcceptsLargeStill(t *testing.T) {
	if testing.Short() {
		t.Skip("large still rendition")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}

	// A valid sparse 24-bit BMP is 100 MP and about 286 MiB on disk logically,
	// crossing both former still-image limits without a large fixture file.
	const side, payloadBytes = 10000, 10000 * 10000 * 3
	var header [54]byte
	copy(header[:], "BM")
	binary.LittleEndian.PutUint32(header[2:], payloadBytes+uint32(len(header)))
	binary.LittleEndian.PutUint32(header[10:], uint32(len(header)))
	binary.LittleEndian.PutUint32(header[14:], 40)
	binary.LittleEndian.PutUint32(header[18:], side)
	binary.LittleEndian.PutUint32(header[22:], side)
	binary.LittleEndian.PutUint16(header[26:], 1)
	binary.LittleEndian.PutUint16(header[28:], 24)
	binary.LittleEndian.PutUint32(header[34:], payloadBytes)

	dir := t.TempDir()
	path := filepath.Join(dir, "source.bmp")
	if err := os.WriteFile(path, header[:], 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, payloadBytes+int64(len(header))); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.RegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("registered images: %d, %v", len(images), err)
	}
	session, err := OpenPreviewSession(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	got, err := session.LookupRendition(t.Context(), PreviewRequest{ImageID: images[0].ID, Tier: 320})
	if err != nil || got.Outcome != PreviewReady || got.Image == nil {
		t.Fatalf("large still rendition: %v, %v", got.Outcome, err)
	}
	if size := got.Image.Bounds().Size(); size != image.Pt(320, 320) {
		t.Fatalf("preview size = %v, want 320×320", size)
	}
}
