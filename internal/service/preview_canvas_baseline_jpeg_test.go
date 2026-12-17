package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestCanvasWideBaselineJPEGPortableDetails(t *testing.T) {
	wide := image.Pt(6000, 16)
	gray := image.NewGray(image.Rectangle{Max: wide})
	for x := 0; x < wide.X; x += 2 {
		gray.SetGray(x, 7, color.Gray{Y: 255})
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, gray, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	original := encoded.Bytes()
	// A standard orientation-6 Exif IFD. Reuse the existing view, not a
	// second full-resolution RGBA buffer.
	exif := append([]byte("Exif\x00\x00"), 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0,
		0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0)
	rotated := insertCanvasJPEGTestSegment(original, 0xe1, exif, 2)
	for _, tc := range []struct {
		name string
		data []byte
		size image.Point
		a, b image.Point
	}{
		{"ordinary", original, wide, image.Pt(500, 7), image.Pt(501, 7)},
		{"EXIF orientation 6", rotated, image.Pt(16, 6000), image.Pt(8, 500), image.Pt(8, 501)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := decodeCanvasCropSource(t.Context(), tc.data, ".jpg", CanvasCrop{SourceSize: tc.size},
				func(context.Context, []byte, int) (bool, error) { calls++; return false, nil },
				func(_ context.Context, pixels image.Image) error {
					if pixels.Bounds().Size() != tc.size {
						t.Fatalf("display dimensions = %v", pixels.Bounds())
					}
					a, _, _, _ := pixels.At(tc.a.X, tc.a.Y).RGBA()
					b, _, _, _ := pixels.At(tc.b.X, tc.b.Y).RGBA()
					if a < 60_000 || b > 2_000 {
						t.Fatalf("original neighboring pixels lost: %d, %d", a, b)
					}
					return nil
				})
			if err != nil || calls != 1 {
				t.Fatalf("native was not tried before portable crop: %d calls, %v", calls, err)
			}
		})
	}
	if _, err := decodeCanvasLargeBaselineJPEG(t.Context(), original, image.Pt(6001, 16)); !errors.Is(err, ErrCanvasCropSourceSize) {
		t.Fatalf("stale display dimensions: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if pixels, err := decodeCanvasLargeBaselineJPEG(ctx, original, wide); pixels != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled decode published %v, error %v", pixels != nil, err)
	}
}

func TestCanvasLargeBaselineJPEGWorkAndColorGate(t *testing.T) {
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 6000, 16)), nil); err != nil {
		t.Fatal(err)
	}
	data := encoded.Bytes()
	if !canvasBaselineJPEGFits(data, 6000, 4000) || canvasBaselineJPEGFits(data, 8192, 8192) {
		t.Fatal("MCU budget should admit 6K 4:2:0 and reject a much larger plane")
	}
	afterScan := len(data) - 2
	// An unrelated comment must not be mistaken for an ICC or frame marker.
	comment := insertCanvasJPEGTestSegment(data, 0xfe, []byte("ICC_PROFILE\x00\xff\xc2"), afterScan)
	if !canvasBaselineJPEGFits(comment, 6000, 16) {
		t.Fatal("ordinary post-scan comment changed admission")
	}
	icc := insertCanvasJPEGTestSegment(data, 0xe2, []byte("ICC_PROFILE\x00fixture"), 2)
	if canvasBaselineJPEGFits(icc, 6000, 16) {
		t.Fatal("profiled input entered an unprofiled portable route")
	}
	rgb := insertCanvasJPEGTestSegment(data, 0xee, append([]byte("Adobe"), make([]byte, 7)...), afterScan)
	if canvasBaselineJPEGFits(rgb, 6000, 16) {
		t.Fatal("late RGB conversion escaped padded-plane admission")
	}
	progressive := bytes.Clone(data)
	marker := bytes.Index(progressive, []byte{0xff, 0xc0})
	if marker < 0 {
		t.Fatal("missing baseline fixture frame marker")
	}
	progressive[marker+1] = 0xc2
	if canvasBaselineJPEGFits(progressive, 6000, 16) {
		t.Fatal("progressive coefficient storage escaped baseline admission")
	}
	sos := bytes.Index(data, []byte{0xff, 0xda})
	second := insertCanvasJPEGTestSegment(data, 0xda, data[sos+4:sos+4+10], afterScan)
	if canvasBaselineJPEGFits(second, 6000, 16) {
		t.Fatal("second scan escaped single-pass admission")
	}
}

func insertCanvasJPEGTestSegment(jpeg []byte, marker byte, payload []byte, at int) []byte {
	length := len(payload) + 2
	result := append(bytes.Clone(jpeg[:at]), 0xff, marker, byte(length>>8), byte(length))
	result = append(result, payload...)
	return append(result, jpeg[at:]...)
}
