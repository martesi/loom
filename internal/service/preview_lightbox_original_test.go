package service

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"loom/internal/media"
)

func TestLightboxRenditionAppliesJPEGOrientation(t *testing.T) {
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 13, 7)), nil); err != nil {
		t.Fatal(err)
	}
	plain := encoded.Bytes()
	if got := decodeLightboxStill(plain, ".jpg"); got == nil || got.Bounds() != image.Rect(0, 0, 13, 7) {
		t.Fatal("ordinary JPEG did not retain its original dimensions")
	}
	exif := []byte{'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	segment := []byte{0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(segment[2:], uint16(len(exif)+2))
	oriented := bytes.Join([][]byte{plain[:2], segment, exif, plain[2:]}, nil)
	if got := decodeLightboxStill(oriented, ".jpg"); got == nil || got.Bounds() != image.Rect(0, 0, 7, 13) {
		t.Fatal("the direct decoder did not apply the JPEG orientation")
	}
	t.Run("orientation in rendered pixels", func(t *testing.T) {
		if _, err := exec.LookPath("ffmpeg"); err != nil {
			t.Skip("FFmpeg is unavailable")
		}
		dir := t.TempDir()
		src, dst := filepath.Join(dir, "test.jpg"), filepath.Join(dir, "test.webp")
		if err := os.WriteFile(src, oriented, 0600); err != nil {
			t.Fatal(err)
		}
		if err := (media.FFmpegProcessor{}).PreviewStaged(t.Context(), src, dst, 640, false); err != nil {
			t.Fatal(err)
		}
		image, err := decodeStagedRendition(t.Context(), dst)
		if err != nil || image == nil || image.Bounds().Dx() != 7 || image.Bounds().Dy() != 13 {
			t.Fatalf("the renderer did not apply JPEG orientation: %v / %v", image, err)
		}
	})
}

func TestLightboxRenditionJPEGMapsAllEXIFOrientations(t *testing.T) {
	original := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			original.SetRGBA(x, y, color.RGBA{R: uint8(1 + y*3 + x), A: 255})
		}
	}
	expected := []string{"123456", "321654", "654321", "456123", "142536", "415263", "635241", "362514"}
	for n, want := range expected {
		orientation := n + 1
		got := orientedJPEG{original, orientation}
		width, height := 3, 2
		if orientation >= 5 {
			width, height = height, width
		}
		if got.Bounds() != image.Rect(0, 0, width, height) {
			t.Fatalf("orientation %d: bounds %v", orientation, got.Bounds())
		}
		var pixels []byte
		for y := range height {
			for x := range width {
				r, _, _, _ := got.At(x, y).RGBA()
				pixels = append(pixels, '0'+byte(r>>8))
			}
		}
		if string(pixels) != want {
			t.Fatalf("orientation %d: %q, want %q", orientation, pixels, want)
		}
	}
}
