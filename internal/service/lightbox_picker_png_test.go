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
	for _, src := range []image.Image{hdr, image.NewGray(image.Rect(0, 0, 3000, 1400))} {
		var out bytes.Buffer
		if err := png.Encode(&out, src); err != nil {
			t.Fatal(err)
		}
		if decodeLightboxPNG(out.Bytes()) != nil {
			t.Fatalf("unsupported original decoded: %T %v", src, src.Bounds())
		}
	}
}
