package service

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStagedStillPreviewKeepsAlphaAndRoundTripsWebP(t *testing.T) {
	pixels := image.NewNRGBA(image.Rect(0, 0, 128, 64))
	for y := range 64 {
		for x := range 128 {
			pixels.SetNRGBA(x, y, color.NRGBA{R: 232, G: 54, B: 23, A: 128})
		}
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, pixels); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "source.png")
	if err := os.WriteFile(src, pngData.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	preview, err := decodeStagedStillPreview(t.Context(), src, 64)
	if err != nil || preview == nil || preview.Bounds() != image.Rect(0, 0, 64, 32) {
		t.Fatalf("resized preview = %v, %v", preview, err)
	}
	var previewBytes bytes.Buffer
	if err := encodeStillPreviewWebP(t.Context(), &previewBytes, preview); err != nil {
		t.Fatal(err)
	}
	cached, err := decodePreviewWebP(t.Context(), previewBytes.Bytes())
	if err != nil || cached.Bounds() != preview.Bounds() {
		t.Fatalf("existing cache reader rejected preview: %v, %v", cached, err)
	}
	for _, img := range []image.Image{preview, cached} {
		sample := color.NRGBAModel.Convert(img.At(20, 16)).(color.NRGBA)
		if sample.R < 200 || sample.R < sample.G+100 || sample.A != 128 {
			t.Fatalf("color or alpha lost: %+v", sample)
		}
	}
}

func TestStagedJPEGDetectsICCByAPP2NotComment(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	pixels := image.NewRGBA(image.Rect(0, 0, 416, 400))
	for y := range 400 {
		for x := range 416 {
			pixels.SetRGBA(x, y, color.RGBA{R: uint8(x / 2), B: uint8(y / 2), A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, pixels, nil); err != nil {
		t.Fatal(err)
	}
	marker := func(kind byte, data []byte) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{0xff, kind}, uint16(len(data)+2)), data...)
	}
	exif := []byte{'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	rotation := marker(0xe1, exif)
	profile := marker(0xe2, []byte("ICC_PROFILE\x00\x01\x01"))
	original := encoded.Bytes()
	stage := func(name string, metadata ...[]byte) string {
		t.Helper()
		path := filepath.Join(dir, name+".jpeg")
		segments := append([][]byte{original[:2], rotation}, metadata...)
		data := bytes.Join(append(segments, original[2:]), nil)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	plain := stage("plain")
	comment := stage("comment", marker(0xfe, profile))
	profiled := stage("profile", profile)
	for _, tc := range []struct {
		tier   int
		bounds image.Rectangle
	}{{640, image.Rect(0, 0, 400, 416)}, {320, image.Rect(0, 0, 320, 333)}} {
		outputs := t.TempDir()
		want, _, err := renderStagedPreview(t.Context(), plain, filepath.Join(outputs, "plain.webp"), tc.tier, false)
		if err != nil || want == nil || want.Bounds() != tc.bounds {
			t.Fatalf("staged JPEG did not keep oriented bounds %v: %v / %v", tc.bounds, want, err)
		}
		got, _, err := renderStagedPreview(t.Context(), comment, filepath.Join(outputs, "comment.webp"), tc.tier, false)
		if err != nil || got == nil || got.Bounds() != tc.bounds {
			t.Errorf("ICC bytes in COM sent a valid oriented JPEG to FFmpeg: wanted %v, error %v", tc.bounds, err)
			continue
		}
		for y := range tc.bounds.Dy() {
			for x := range tc.bounds.Dx() {
				if got.At(x, y) != want.At(x, y) {
					t.Fatalf("comment altered decoded pixel at (%d,%d)", x, y)
				}
			}
		}
	}
	got, _, err := renderStagedPreview(t.Context(), profiled, filepath.Join(dir, "profile.webp"), 640, false)
	if got != nil || !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("real APP2 ICC marker did not retain the FFmpeg route: %v / %v", got, err)
	}
}
