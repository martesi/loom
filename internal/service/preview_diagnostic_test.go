package service

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"
)

func TestNativeDecodeFailureReportsOnlySafeCauseAndBudget(t *testing.T) {
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewGray(image.Rect(0, 0, 3840, 3840)), nil); err != nil {
		t.Fatal(err)
	}
	want := "stage=original_decode decoder=jpeg cause=decoder_rejected width=3840 height=3840 pixel_limit=16777216"
	if got := nativeDecodeFailure("original_decode", "/private/secret.jpg", jpegBytes.Bytes()).String(); got != want {
		t.Fatalf("JPEG cause: %q, want %q", got, want)
	}
	profiledWebP := webpEXIFTestFixture(previewFixture(t), image.Pt(75, 100), 0x20, webpTestChunk("ICCP", []byte("profile")))
	want = "stage=linked_decode decoder=webp cause=icc_profile"
	if got := nativeDecodeFailure("linked_decode", "/private/secret.webp", profiledWebP).String(); got != want {
		t.Fatalf("WebP cause: %q, want %q", got, want)
	}
}
