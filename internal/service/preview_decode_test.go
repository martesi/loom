package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"io"
	"math"
	"testing"

	"golang.org/x/image/webp"
)

// Small lossless fixture from golang.org/x/image/testdata (BSD-3-Clause).
const fixtureWebP = "UklGRrIBAABXRUJQVlA4TKUBAAAvSsAYAA8w//M///MfeJAkbXvaSG7m8Q3GfYSBJekwQztm/IcZlgwnmWImn2BK7aFmBtnVir6q//8VOkFE/xm4baTIu8c48ArEo6+B3zFKYln3pqClSCKX0begFTAXFOLXHSyF8cCNcZEG4OywuA4KVVfJCiArU7GAgJI8+lJP/OKMT/fBAjevg1cYB7YVkFuWga2lyPi5I0HFy5YTpWIHg0RZpkniRVW9odHAKOwosWuOGdxIyn2OvaCDvhg/we6TwadPBPbqBV58MsLmMJ8yZnOWk8SRz4N+QoyPL+MnamzMvcE1rHNEr91F9GKZPVUcS9w7PhhH36suB9qPeYb/oLk6cuTiJ0wOK3m5h1cKjW6EVZCYMK7dxcKCBdgP9HkKr9gkAO2P8GKZGWVdIAatQa+1IDpt6qyorVwdy01xdW8Jkfk6xjEXmVQQ+HQdFr6OKhIN34dXWq0+0qr6EJSCeeVLH9+gvGTLyqM65PQ44ihzlTXxQKjKbAvshXgir7Lil9w4L2bvMycmjQcqXaMCO6BlY28i+FOLzbfI1vEqxAhotocAAA=="

func previewFixture(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(fixtureWebP)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPreviewDecodeValidAndInvalid(t *testing.T) {
	data := previewFixture(t)
	img, err := decodePreviewWebP(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Empty() {
		t.Fatal("empty image")
	}
	_, _, _, alpha := img.At(img.Bounds().Min.X, img.Bounds().Min.Y).RGBA()
	if alpha == 0 {
		t.Fatal("unexpected transparent pixel")
	}
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, []byte("malformed"), data[:24], pngBytes.Bytes()} {
		if _, err := decodePreviewWebP(context.Background(), bad); err == nil {
			t.Fatal("accepted invalid image")
		}
	}
}

func TestPreviewDecodeDimensionLimits(t *testing.T) {
	for _, size := range [][2]int{{0, 1}, {-1, 1}, {1, 0}, {math.MaxInt, math.MaxInt}, {4097, 1}, {4096, 4096}} {
		if validPreviewDimensions(size[0], size[1]) {
			t.Fatalf("accepted dimensions %v", size)
		}
	}
	if !validPreviewDimensions(640, 480) {
		t.Fatal("rejected valid dimensions")
	}
	// VP8X declares an oversized canvas before any pixel data is decoded.
	header := []byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\xff\x1f\x00\x00\x00\x00")
	config, err := webp.DecodeConfig(bytes.NewReader(header))
	if err != nil || config.Width != 8192 || config.Height != 1 {
		t.Fatalf("fixture config: %v %v", config, err)
	}
	called := false
	decode := func(io.Reader) (image.Image, error) { called = true; return nil, nil }
	if _, err := decodePreviewWebPWith(context.Background(), header, decode); err == nil || called {
		t.Fatal("oversized canvas reached decoder")
	}
}

func TestPreviewDecodeBoundsAndCancellation(t *testing.T) {
	data := previewFixture(t)
	wrong := func(io.Reader) (image.Image, error) { return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil }
	if _, err := decodePreviewWebPWith(context.Background(), data, wrong); err == nil {
		t.Fatal("accepted mismatched bounds")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := decodePreviewWebP(ctx, data); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancel: %v", err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	decode := func(r io.Reader) (image.Image, error) { cancel(); return wrong(r) }
	if _, err := decodePreviewWebPWith(ctx, data, decode); !errors.Is(err, context.Canceled) {
		t.Fatalf("post-cancel: %v", err)
	}
}

func TestPreviewDecodeEncodedByteLimit(t *testing.T) {
	data := make([]byte, maxConfinedPreviewBytes+1)
	copy(data, previewFixture(t))
	if img, err := decodePreviewWebP(context.Background(), data); err == nil || img != nil {
		t.Fatal("accepted encoded data above byte limit")
	}
}

func TestPreviewDecodeWebPCanvasMismatch(t *testing.T) {
	fixture := previewFixture(t)
	header := []byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
	data := append(header, fixture[12:]...)
	binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)-8))
	config, err := webp.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width != 1 || config.Height != 1 {
		t.Fatalf("extended canvas: %+v, %v", config, err)
	}
	if img, err := decodePreviewWebP(context.Background(), data); err == nil || img != nil {
		t.Fatal("accepted mismatched WebP canvas and image dimensions")
	}
}
