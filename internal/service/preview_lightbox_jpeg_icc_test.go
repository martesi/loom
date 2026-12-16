//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"testing"
)

func TestLightboxPlatformDecoderChecksAPP2InsteadOfCommentBytes(t *testing.T) {
	const width, height = 4200, 60
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, image.NewGray(image.Rect(0, 0, width, height)), nil); err != nil {
		t.Fatal(err)
	}
	original := buffer.Bytes()
	marker := func(kind byte, content []byte) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{0xff, kind}, uint16(2+len(content))), content...)
	}
	profile := marker(0xe2, []byte("ICC_PROFILE\x00\x01\x01"))
	commented := bytes.Join([][]byte{original[:2], marker(0xfe, profile), original[2:]}, nil)
	if pixels, err := jpeg.Decode(bytes.NewReader(commented)); err != nil || pixels.Bounds() != image.Rect(0, 0, width, height) {
		t.Fatalf("the comment fixture is not a valid JPEG: %v", err)
	}
	decoderCalls := 0
	decode := func(_ context.Context, _ []byte, w, h, orientation int) image.Image {
		decoderCalls++
		if w != width || h != height || orientation != 1 {
			t.Fatalf("incorrect decoder admission: %dx%d, orientation %d", w, h, orientation)
		}
		return image.NewGray(image.Rect(0, 0, w, h))
	}
	if got := tryLargeLightboxJPEG(t.Context(), commented, decode); got == nil {
		t.Fatal("ICC bytes in a JPEG comment blocked original rendering")
	}
	for _, pos := range []int{2, len(original) - 2} {
		profiled := bytes.Join([][]byte{original[:pos], profile, original[pos:]}, nil)
		if got := tryLargeLightboxJPEG(t.Context(), profiled, decode); got != nil {
			t.Fatal("actual APP2 ICC marker was admitted")
		}
	}
	if decoderCalls != 1 {
		t.Fatalf("platform decoder calls = %d, want only the unprofiled comment fixture", decoderCalls)
	}
}
