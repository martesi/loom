package nativeui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"
)

func TestWindowsLightboxWICJPEGRendersEXIFOrientations(t *testing.T) {
	const width, height = 4200, 600
	bounds := image.Rect(0, 0, width, height)
	source := image.NewRGBA(bounds)
	colors := [4]color.RGBA{{R: 232, A: 255}, {G: 232, A: 255}, {B: 232, A: 255}, {R: 232, G: 232, A: 255}}
	for i, marker := range colors {
		x, y := (i%2)*(width/2), (i/2)*(height/2)
		draw.Draw(source, image.Rect(x, y, x+width/2, y+height/2), image.NewUniform(marker), image.Point{}, draw.Src)
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, source, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	decoder := lightboxPlatformJPEG()
	if decoder == nil {
		t.Fatal("Windows JPEG codec missing")
	}
	for i, corners := range [8][4]int{{0, 1, 2, 3}, {1, 0, 3, 2}, {3, 2, 1, 0}, {2, 3, 0, 1}, {0, 2, 1, 3}, {2, 0, 3, 1}, {3, 1, 2, 0}, {1, 3, 0, 2}} {
		orientation := i + 1
		got := decoder(t.Context(), encoded.Bytes(), width, height, orientation)
		want := bounds.Size()
		if orientation >= 5 {
			want.X, want.Y = want.Y, want.X
		}
		if got == nil || got.Bounds() != (image.Rectangle{Max: want}) {
			t.Fatalf("orientation %d did not decode original at %v", orientation, want)
		}
		for k, marker := range corners {
			x, y := want.X*(1+2*(k%2))/4, want.Y*(1+2*(k/2))/4
			got := color.RGBAModel.Convert(got.At(x, y)).(color.RGBA)
			target := colors[marker]
			if absInt(int(got.R)-int(target.R)) > 12 || absInt(int(got.G)-int(target.G)) > 12 ||
				absInt(int(got.B)-int(target.B)) > 12 || got.A != 255 {
				t.Fatalf("orientation %d corner %d = %v, want %v", orientation, k, got, target)
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if decoder(ctx, encoded.Bytes(), width, height, 1) != nil || decoder(t.Context(), encoded.Bytes(), width-1, height, 1) != nil {
		t.Fatal("canceled or dimension-mismatched source was accepted")
	}
}
