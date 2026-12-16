package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"golang.org/x/image/webp"
	"os"
	"path/filepath"
	"testing"
)

func TestStillReplacementRejectsAnimationByContent(t *testing.T) {
	for _, tc := range []struct{ name, contents string }{
		{"PNG animation chunk", "\x89PNG\r\n\x1a\n\x00\x00\x00\x00acTL\x00\x00\x00\x00"},
		{"WebP animation flag", "RIFF\x0e\x00\x00\x00WEBPVP8X\x01\x00\x00\x00\x02\x00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Misleading extensions must not skip the container check.
			path := filepath.Join(t.TempDir(), "image.jpg")
			if err := os.WriteFile(path, []byte(tc.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := CheckStillReplacement(t.Context(), path); !errors.Is(err, ErrAnimatedStillReplacement) {
				t.Fatalf("animation guard error = %v", err)
			}
		})
	}
}

func TestStillReplacementIgnoresAPNGChunkNamesInWebP(t *testing.T) {
	// Extended 2×2 static WebP, with alpha and an unknown RIFF chunk.
	imageData := []byte("VP8L\x11\x00\x00\x00/\x01\x40\x00\x10\x07\x50\xc1\x6a\x55\xb5\xdc\x81\x88\xe8\x7f\x00\x00")
	for _, kind := range []string{"acTL", "fcTL", "fdAT"} {
		t.Run(kind, func(t *testing.T) {
			contents := []byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x10\x00\x00\x00\x01\x00\x00\x01\x00\x00")
			contents = append(contents, imageData...)
			contents = append(contents, []byte(kind+"\x02\x00\x00\x00ok")...)
			binary.LittleEndian.PutUint32(contents[4:8], uint32(len(contents)-8))
			got, err := webp.Decode(bytes.NewReader(contents))
			if err != nil || got.Bounds().Dx() != 2 || got.Bounds().Dy() != 2 {
				t.Fatalf("fixture is not a readable WebP: %v", err)
			}
			path := filepath.Join(t.TempDir(), "still.webp")
			if err := os.WriteFile(path, contents, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := CheckStillReplacement(t.Context(), path); err != nil {
				t.Fatalf("static WebP rejected: %v", err)
			}
		})
	}
}
