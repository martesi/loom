package service

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"slices"
	"testing"
	"time"
)

func TestLightboxGIFCompositesDisposalAndBoundsDecodedFrames(t *testing.T) {
	red := color.RGBA{R: 230, A: 255}
	green := color.RGBA{G: 210, A: 255}
	blue := color.RGBA{B: 200, A: 255}
	palette := color.Palette{color.RGBA{}, red, green, blue}
	first := image.NewPaletted(image.Rect(0, 0, 1, 1), palette)
	first.SetColorIndex(0, 0, 1)
	previous := image.NewPaletted(image.Rect(0, 0, 2, 1), palette)
	previous.SetColorIndex(1, 0, 3)
	background := image.NewPaletted(image.Rect(2, 0, 3, 1), palette)
	background.SetColorIndex(2, 0, 2)
	last := image.NewPaletted(image.Rect(3, 0, 4, 1), palette)
	last.SetColorIndex(3, 0, 3)

	fixture := gif.GIF{
		Image:     []*image.Paletted{first, previous, background, last},
		Delay:     []int{1, 2, 9, 25},
		Disposal:  []byte{gif.DisposalNone, gif.DisposalPrevious, gif.DisposalBackground, gif.DisposalNone},
		LoopCount: 2,
		Config:    image.Config{Width: 4, Height: 1, ColorModel: palette},
	}
	data := encodeLightboxTestGIF(t, fixture)
	animation := decodeLightboxGIF(t.Context(), data)
	if animation == nil || animation.LoopCount != 2 || len(animation.Frames) != 4 {
		t.Fatalf("wrong GIF timeline: %+v", animation)
	}
	pixels := [][4]color.RGBA{
		{red, {}, {}, {}},
		{red, blue, {}, {}},
		{red, {}, green, {}},
		{red, {}, {}, blue},
	}
	delays := []time.Duration{100 * time.Millisecond, 20 * time.Millisecond, 90 * time.Millisecond, 250 * time.Millisecond}
	for i, frame := range animation.Frames {
		for x, want := range pixels[i] {
			if got := frame.Image.RGBAAt(x, 0); got != want {
				t.Fatalf("GIF frame %d pixel %d = %v, want %v", i, x, got, want)
			}
		}
		if frame.Delay != delays[i] {
			t.Fatalf("GIF frame %d delay = %s, want %s", i, frame.Delay, delays[i])
		}
	}

	large := bytes.Clone(data)
	binary.LittleEndian.PutUint16(large[6:8], 4096)
	binary.LittleEndian.PutUint16(large[8:10], 4096)
	fixture.Image = slices.Repeat([]*image.Paletted{first}, lightboxGIFMaxFrames+1)
	fixture.Delay = make([]int, len(fixture.Image))
	fixture.Disposal = nil
	many := encodeLightboxTestGIF(t, fixture)
	fixture.Image = fixture.Image[:8]
	fixture.Delay = fixture.Delay[:8]
	fixture.Config.Width, fixture.Config.Height = 1400, 1400
	aggregate := encodeLightboxTestGIF(t, fixture)
	badRect := bytes.Clone(data)
	desc := bytes.Index(badRect, []byte{0x2c, 0, 0, 0, 0, 1, 0, 1, 0})
	if desc < 0 {
		t.Fatal("fixture has no first image descriptor")
	}
	binary.LittleEndian.PutUint16(badRect[desc+5:desc+7], 4096)
	for name, invalid := range map[string][]byte{
		"canvas": large, "frame count": many, "aggregate": aggregate, "frame rectangle": badRect, "truncated": data[:len(data)-1],
	} {
		if admitLightboxGIF(invalid) {
			t.Errorf("GIF %s reached the unbounded decoder", name)
		}
	}
}

func TestLightboxGIFPreflightMatchesDecoderBlockBoundaries(t *testing.T) {
	palette := color.Palette{color.Black, color.White}
	frame := image.NewPaletted(image.Rect(0, 0, 1, 1), palette)
	fixture := encodeLightboxTestGIF(t, gif.GIF{
		Image: []*image.Paletted{frame, frame}, Delay: []int{10, 10},
		LoopCount: -1, Config: image.Config{Width: 1, Height: 1, ColorModel: palette},
	})
	header := 13 + len(palette)*3
	withExtension := func(extension []byte) []byte {
		with := make([]byte, 0, len(fixture)+len(extension))
		return append(append(append(with, fixture[:header]...), extension...), fixture[header:]...)
	}
	for name, extension := range map[string][]byte{
		"plain text":      append(append([]byte{0x21, 0x01, 12}, make([]byte, 12)...), 1, 'x', 0),
		"application":     append(append([]byte{0x21, 0xff, 11}, "TESTAPP0000"...), 0),
		"old application": append(append([]byte{0x21, 0xff, 10}, "TESTAPP000"...), 1, 'x', 0),
		"comment":         {0x21, 0xfe, 1, 'x', 1, 'y', 0},
		"graphic control": {0x21, 0xf9, 4, 0, 10, 0, 0, 0},
	} {
		data := withExtension(extension)
		if animation := decodeLightboxGIF(t.Context(), data); animation == nil || len(animation.Frames) != 2 {
			t.Errorf("valid %s changed the two-frame animation", name)
		}
	}
	for name, extension := range map[string][]byte{
		"invalid text size":          {0x21, 0x01, 2, 0, 0, 0},
		"invalid app size":           {0x21, 0xff, 3, 'a', 'p', 'p', 0},
		"empty app header":           {0x21, 0xff, 0, 0},
		"invalid graphic length":     {0x21, 0xf9, 3, 0, 10, 0, 0},
		"invalid graphic terminator": {0x21, 0xf9, 4, 0, 10, 0, 0, 1, 0, 0},
		"unknown extension":          {0x21, 0x80, 0},
	} {
		if admitLightboxGIF(withExtension(extension)) {
			t.Errorf("preflight accepted %s", name)
		}
	}
	// The writer uses a two-bit minimum LZW size with this palette.
	imageBlock := bytes.Index(fixture[header:], []byte{0x2c, 0, 0, 0, 0, 1, 0, 1, 0, 0, 2})
	if imageBlock < 0 {
		t.Fatal("fixture has no matching image block")
	}
	badLZW := bytes.Clone(fixture)
	badLZW[header+imageBlock+10] = 1
	if admitLightboxGIF(badLZW) {
		t.Fatal("preflight accepted an invalid LZW minimum code size")
	}
}

func encodeLightboxTestGIF(t *testing.T, fixture gif.GIF) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &fixture); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
