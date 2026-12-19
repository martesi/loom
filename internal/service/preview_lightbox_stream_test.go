//go:build linux || windows

package service

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestLightboxStreamsJPEGAcrossDetachedLimit(t *testing.T) {
	var encoded bytes.Buffer
	bounds := image.Rect(0, 0, 4000, 3000)
	if err := jpeg.Encode(&encoded, image.NewGray(bounds), nil); err != nil {
		t.Fatal(err)
	}
	// Legal COM segments change the compressed length but not the pixels.
	// Both fit the streamed 25 MP budget; neither fits the buffered ~8 MP budget.
	data := encoded.Bytes()
	for _, tc := range []struct {
		name string
		size int
	}{
		{"below", lightboxOriginalInputBudget - 1},
		{"above", lightboxOriginalInputBudget + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "padded.jpg")
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = file.Close() })
			if _, err := file.Write(data[:2]); err != nil {
				t.Fatal(err)
			}
			segment := make([]byte, 2+65535)
			segment[0], segment[1] = 0xff, 0xfe
			for remaining := tc.size - len(data); remaining > 0; {
				n := min(remaining, len(segment))
				if tail := remaining - n; tail > 0 && tail < 4 {
					n -= 4 - tail
				}
				binary.BigEndian.PutUint16(segment[2:4], uint16(n-2))
				if _, err := file.Write(segment[:n]); err != nil {
					t.Fatal(err)
				}
				remaining -= n
			}
			if _, err := file.Write(data[2:]); err != nil {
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
		})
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
