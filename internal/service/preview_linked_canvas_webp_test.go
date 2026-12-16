//go:build linux || windows

package service

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"

	vpxwebp "github.com/gen2brain/vpx/webp"

	"loom/internal/store"
)

func TestLinkedCanvasKnownSRGBWebPReachesOriginalQuality(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	// Public CC0 profile: github.com/saucecontrol/Compact-ICC-Profiles
	// at bdd84663061bc4ae95ca70decff54f581e27f702, profiles/sRGB-v2-micro.icc.
	canonical, err := os.ReadFile("testdata/sRGB-v2-micro.icc")
	if err != nil {
		t.Fatal(err)
	}
	variant := bytes.Clone(canonical)
	variant[143] = 28 // The affected writer changed only the description tag length.
	altered := bytes.Clone(canonical)
	altered[310] ^= 1 // Alter the red XYZ color matrix without changing the description.

	size := image.Pt(1440, 1440)
	src := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{R: 220, A: 255}), image.Point{}, draw.Src)
	draw.Draw(src, image.Rect(720, 0, 1440, 1440), image.NewUniform(color.RGBA{B: 220, A: 255}), image.Point{}, draw.Src)
	var raw bytes.Buffer
	if err := vpxwebp.Encode(&raw, src, vpxwebp.EncodeOptions{Quality: 80, Method: 0, Threads: 1}); err != nil {
		t.Fatal(err)
	}
	extended := webpEXIFTestFixture(raw.Bytes(), size, 0x20)
	withProfiles := func(profiles ...[]byte) []byte {
		data := bytes.Clone(extended[:30]) // RIFF + VP8X; ICCP belongs before the frame.
		for _, profile := range profiles {
			data = append(data, webpTestChunk("ICCP", profile)...)
		}
		data = append(data, extended[30:]...)
		binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)-8))
		return data
	}
	t.Run("unknown-or-ambiguous-profile-still-needs-color-management", func(t *testing.T) {
		for _, data := range [][]byte{withProfiles(altered), withProfiles(canonical, canonical), withProfiles(), withProfiles(canonical[:455])} {
			got, err := decodeNativeStillRendition(t.Context(), data, ".webp", 2048, true)
			if err != nil || got != nil {
				t.Fatalf("expected existing non-native route, got %v / %v", got, err)
			}
		}
	})
	for _, tc := range []struct {
		name    string
		profile []byte
	}{{"canonical", canonical}, {"short-description", variant}, {"unknown-with-warm-fallback", altered}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(t.TempDir(), "original.webp")
			if err := os.WriteFile(target, withProfiles(tc.profile), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(dir, "linked.webp")); err != nil {
				t.Skipf("file symlink unavailable: %v", err)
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
				t.Fatalf("register linked WebP: %d / %v", len(rows), err)
			}
			s, err := OpenPreviewSession(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.CloseError() }()
			if img, err := decodeNativeStillRendition(t.Context(), withProfiles(tc.profile), ".webp", 2048, false); err != nil || img != nil {
				t.Fatal("staged preview unexpectedly changed its ICC route")
			}
			req := PreviewRequest{ImageID: rows[0].ID, Tier: 2048}
			if tc.name == "unknown-with-warm-fallback" {
				info, err := os.Stat(target)
				if err != nil {
					t.Fatal(err)
				}
				token := previewRevision(rows[0].FilePath, info.Size(), info.ModTime(), rows[0].SourceRevision)
				cache, err := previewCacheName(req.ImageID, req.Tier, token)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, cache), previewFixture(t), 0600); err != nil {
					t.Fatal(err)
				}
				got, err := s.LookupCanvasRendition(t.Context(), req)
				if err != nil || got.Outcome != PreviewReady || posterLongEdge(got) != 100 || got.Diagnostic.cause != "icc_profile" {
					t.Fatalf("small cached fallback lost pixels or cause: %+v / %v", got, err)
				}
				return
			}
			got, err := s.LookupCanvasRendition(t.Context(), req)
			if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds().Size() != size {
				t.Fatalf("Canvas tier %d lost %v original: outcome=%v err=%v", req.Tier, size, got.Outcome, err)
			}
			for _, x := range []int{200, 1200} {
				r, _, b, a := got.Image.At(x, 720).RGBA()
				if a != 65535 || x < 720 && (r < 50000 || b > 5000) || x >= 720 && (b < 50000 || r > 5000) {
					t.Fatalf("wrong Canvas pixels at x=%d: red=%d blue=%d alpha=%d", x, r, b, a)
				}
			}
		})
	}
}
