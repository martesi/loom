//go:build linux || windows

package service

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
)

func TestLightboxPickerPNGRequiresDisplayedProof(t *testing.T) {
	root, id, path, _ := ownedPickerCopyFixture(t)
	s, err := OpenPreviewSession(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	row, err := s.inner.pickerCopyRow(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	req := PreviewRequest{ImageID: id, Tier: 640}
	for _, mismatch := range []pickerCopyRow{
		{path: path + ".png", revision: row.revision, fingerprint: row.fingerprint},
		{path: path, revision: row.revision + 1, fingerprint: row.fingerprint},
		{path: path, revision: row.revision, fingerprint: strings.Repeat("0", 64)},
	} {
		res, handled, err := s.LookupLightboxPickerPNG(t.Context(), req, mismatch.path, mismatch.revision, mismatch.fingerprint)
		if !handled || !errors.Is(err, errPreviewSnapshotStale) || res.Outcome != PreviewMiss || res.Image != nil {
			t.Fatalf("mismatched displayed source loaded original pixels: %+v / %v / %v", res, handled, err)
		}
	}
	res, handled, err := s.LookupLightboxPickerPNG(t.Context(), req, path, row.revision, row.fingerprint)
	if !handled || err != nil || res.Outcome != PreviewReady || res.Image == nil {
		t.Fatalf("the current original was not returned: %+v / %v / %v", res, handled, err)
	}
	s.ParkLightboxOriginal(nil)
	reopened, handled, err := s.LookupLightboxPickerPNG(t.Context(), req, path, row.revision, row.fingerprint)
	if !handled || err != nil || reopened.Image != res.Image {
		t.Fatalf("Picker Copy reopen did not share the original buffer: %+v / %v", reopened, err)
	}
	if err := os.WriteFile(path, scannedPNGPixel(t, color.RGBA{B: 240, A: 255}), 0o600); err != nil {
		t.Fatal(err)
	}
	res, handled, err = s.LookupLightboxPickerPNG(t.Context(), req, path, row.revision, row.fingerprint)
	if !handled || !errors.Is(err, errPreviewSnapshotStale) || res.Outcome != PreviewMiss || res.Image != nil {
		t.Fatalf("the changed original reached the displayed source identity: %+v / %v / %v", res, handled, err)
	}
}

func TestLightboxPickerPNGDecodeBounds(t *testing.T) {
	hdr := image.NewRGBA64(image.Rect(0, 0, 2, 2))
	hdr.SetRGBA64(0, 0, color.RGBA64{R: 0x1234, A: 0xffff})
	for _, tc := range []struct {
		src  image.Image
		want bool
	}{
		{hdr, false},
		{image.NewGray(image.Rect(0, 0, 3000, 1400)), true},
		{image.NewGray(image.Rect(0, 0, 4096, 2049)), false},
	} {
		var out bytes.Buffer
		if err := png.Encode(&out, tc.src); err != nil {
			t.Fatal(err)
		}
		if got := decodeLightboxPNG(out.Bytes()) != nil; got != tc.want {
			t.Fatalf("original admission = %t for %T %v, want %t", got, tc.src, tc.src.Bounds(), tc.want)
		}
	}
}
