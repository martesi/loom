//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"loom/internal/store"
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

func TestWideSelectedJPEGRejectsUnrecognizedICCWithoutChangingSmallOriginals(t *testing.T) {
	profile, err := os.ReadFile("testdata/sRGB-v2-micro.icc")
	if err != nil || !knownSRGBColorProfile(profile) {
		t.Fatalf("expected the existing sRGB fixture: %v", err)
	}
	unknown := bytes.Clone(profile)
	tag := bytes.Index(unknown, []byte("rXYZ"))
	if tag == -1 {
		t.Fatal("fixture has no red-primary XYZ color tag")
	}
	offset := int(binary.BigEndian.Uint32(unknown[tag+4:]))
	if offset+10 >= len(unknown) {
		t.Fatal("fixture XYZ tag is out of bounds")
	}
	unknown[offset+10] ^= 1

	for _, width := range []int{3200, 5000} {
		var buffer bytes.Buffer
		if err := jpeg.Encode(&buffer, image.NewGray(image.Rect(0, 0, width, 80)), nil); err != nil {
			t.Fatal(err)
		}
		tagged := func(icc []byte) []byte {
			payload := append([]byte("ICC_PROFILE\x00\x01\x01"), icc...)
			return insertCanvasJPEGTestSegment(buffer.Bytes(), 0xe2, payload, 2)
		}
		if got, _ := decodeSelectedLightboxOriginal(t.Context(), tagged(profile), ".jpg", nil); got == nil || got.Bounds() != image.Rect(0, 0, width, 80) {
			t.Fatalf("known sRGB profile blocked original width %d", width)
		}
		pixels, _ := decodeSelectedLightboxOriginal(t.Context(), tagged(unknown), ".jpg", nil)
		if width <= maxPreviewAxis {
			if pixels == nil {
				t.Fatal("new admission changed already-supported small profile behavior")
			}
			continue
		}
		if pixels != nil {
			t.Fatal("widened original path silently ignored an unrecognized color profile")
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "profiled.jpg"), tagged(unknown), 0600); err != nil {
			t.Fatal(err)
		}
		repo, err := store.Bootstrap(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer repo.Close()
		if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
			t.Fatal(err)
		}
		rows, err := repo.ListImages()
		if err != nil || len(rows) != 1 {
			t.Fatalf("register profile fixture: %d / %v", len(rows), err)
		}
		row := rows[0]
		session, err := OpenPreviewSession(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer session.CloseError()
		got, lookupErr := session.LookupLightboxRendition(t.Context(), PreviewRequest{ImageID: row.ID, Tier: 640},
			row.FilePath, row.SourceRevision, row.SourceFingerprint)
		if got.OriginalIssue != LightboxOriginalColorProfile || !strings.Contains(got.Diagnostic.String(), "cause=icc_profile") ||
			(got.Image != nil && got.Image.Bounds().Dx() == width) {
			t.Fatalf("profile refusal lost its diagnostic: %v / %v / %v", got.OriginalIssue, got.Diagnostic, lookupErr)
		}
	}
}
