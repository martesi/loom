//go:build linux || windows

package service

import (
	"bytes"
	"compress/zlib"
	"image/color"
	"testing"
)

func TestLightboxRenditionPNGIgnoresCompressedTextWithoutWideningFFmpegAdmission(t *testing.T) {
	fill := color.RGBA{G: 231, A: 255}
	still := scannedPNGPixel(t, fill)
	var text bytes.Buffer
	w := zlib.NewWriter(&text)
	if _, err := w.Write([]byte("Harmless image caption.")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	const afterIHDR = 33
	add := func(name string, contents []byte) []byte {
		return bytes.Join([][]byte{still[:afterIHDR], scannedPNGChunk(name, contents), still[afterIHDR:]}, nil)
	}
	for _, tc := range []struct{ name, header string }{
		{"zTXt", "Caption\x00\x00"}, {"iTXt", "Caption\x00\x01\x00\x00\x00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tagged := add(tc.name, append([]byte(tc.header), text.Bytes()...))
			pixels, _ := decodeSelectedLightboxOriginal(t.Context(), tagged, ".png", nil)
			if pixels == nil || color.RGBAModel.Convert(pixels.At(0, 0)).(color.RGBA) != fill {
				t.Fatal("direct decoder did not return the original pixels")
			}
			if admitScannedPNGChunks(tagged) {
				t.Fatal("compressed text reached the FFmpeg admission")
			}
		})
	}
	for _, tagged := range [][]byte{
		add("iCCP", []byte("Profile\x00\x00")),
		add("acTL", make([]byte, 8)),
		add("iTXt", make([]byte, maxScannedPNGAncillary+1)),
	} {
		if pixels, _ := decodeSelectedLightboxOriginal(t.Context(), tagged, ".png", nil); pixels != nil {
			t.Fatal("relaxed text rule admitted protected metadata or bypassed the ancillary budget")
		}
	}
}
