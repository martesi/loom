//go:build linux || windows

package service

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestLightboxStreamsJPEGOverDetachedLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized.jpg")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	var encoded bytes.Buffer
	bounds := image.Rect(0, 0, 12, 8)
	if err := jpeg.Encode(&encoded, image.NewGray(bounds), nil); err != nil {
		file.Close()
		t.Fatal(err)
	}
	// A repeated legal COM segment crosses the old limit with only 96 pixels.
	data := encoded.Bytes()
	segment := make([]byte, 2+65535)
	copy(segment, []byte{0xff, 0xfe, 0xff, 0xff})
	if _, err := file.Write(data[:2]); err != nil {
		file.Close()
		t.Fatal(err)
	}
	for n := 2; n <= lightboxOriginalInputBudget; n += len(segment) {
		if _, err := file.Write(segment); err != nil {
			file.Close()
			t.Fatal(err)
		}
	}
	if _, err := file.Write(data[2:]); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("registered images = %d, %v", len(rows), err)
	}
	row := rows[0]
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { <-session.Close() })
	got, err := session.LookupLightboxRendition(t.Context(), PreviewRequest{ImageID: row.ID, Tier: 640}, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds() != bounds || got.OriginalIssue != "" {
		t.Fatalf("original = %+v / %v", got, err)
	}
}

func TestStreamedLightboxPNGChecksWholeFile(t *testing.T) {
	var encoded bytes.Buffer
	bounds := image.Rect(0, 0, 23, 19)
	if err := png.Encode(&encoded, image.NewRGBA(bounds)); err != nil {
		t.Fatal(err)
	}
	data := encoded.Bytes()
	got, err := decodeStreamedLightboxPNG(t.Context(), bytes.NewReader(data))
	if err != nil || got == nil || got.Bounds() != bounds {
		t.Fatalf("original = %v / %v", got, err)
	}
	bad := bytes.Clone(data)
	bad[len(bad)-1] ^= 0xff
	if _, err := decodeStreamedLightboxPNG(t.Context(), bytes.NewReader(bad)); err == nil {
		t.Fatal("streamed PNG accepted a corrupt IEND checksum")
	}
}
