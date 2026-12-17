//go:build linux || windows

package service

import (
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestLargeLinkedJPEGVisibleOriginalAndCanvasOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		axis int
	}{{"visible-original", 3840}, {"over-axis", maxPreviewAxis + 1}} {
		t.Run(tc.name, func(t *testing.T) {
			axis := tc.axis
			dir := t.TempDir()
			target, link := filepath.Join(t.TempDir(), "original.jpg"), filepath.Join(dir, "linked.jpg")
			f, err := os.Create(target)
			if err != nil {
				t.Fatal(err)
			}
			encodeErr := jpeg.Encode(f, image.NewGray(image.Rect(0, 0, axis, 3840)), nil)
			if err := joinRenditionErrors(encodeErr, f.Close()); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Skipf("file symlink unavailable: %v", err)
			}
			r, err := store.Bootstrap(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if _, err := r.ScanAndRegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			rows, err := r.ListImages()
			if err != nil || len(rows) != 1 {
				t.Fatalf("registered %d rows: %v", len(rows), err)
			}
			row := rows[0]
			s, err := OpenPreviewSession(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer s.CloseError()
			req := PreviewRequest{ImageID: row.ID, Tier: 2048}
			assertPassiveMiss := func() {
				for _, lookup := range []func(context.Context, PreviewRequest) (PreviewResult, error){s.Lookup, s.LookupRendition, s.LookupPosterRendition} {
					if got, _ := lookup(t.Context(), req); got.Image != nil {
						t.Fatal("large decode leaked to a passive poster lookup")
					}
				}
			}
			assertPassiveMiss()
			canvas, canvasErr := s.LookupCanvasRendition(t.Context(), req)
			lightbox, lightboxErr := s.LookupLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
			if axis > maxPreviewAxis {
				want := image.Rect(0, 0, axis, 3840)
				if canvas.Image != nil {
					t.Fatal("over-axis portable decode leaked into Canvas")
				}
				if lightboxErr != nil || lightbox.Outcome != PreviewReady || lightbox.Image == nil ||
					lightbox.Image.Bounds() != want || !lightbox.ViewOnly || lightbox.ThumbnailOnly {
					t.Fatalf("selected portable original did not render at full size: %v %v", lightbox.Outcome, lightboxErr)
				}
				decoder := func(_ context.Context, _ []byte, w, h, orientation int) image.Image {
					if w != axis || h != 3840 || orientation != 1 {
						t.Fatal("incorrect checked native input")
					}
					return image.NewGray(want)
				}
				native, err := s.LookupLightboxRenditionWithDecoder(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint, decoder)
				if err != nil || native.Image == nil || native.Image.Bounds() != want || !native.ViewOnly || native.ThumbnailOnly {
					t.Fatalf("verified link did not use the existing platform axis budget: %+v %v", native, err)
				}
				return
			}
			if canvasErr != nil || canvas.Outcome != PreviewReady || canvas.Image == nil || canvas.Image.Bounds().Size() != image.Pt(2048, 2048) {
				t.Fatalf("Canvas did not render 2048px: %+v, %v", canvas, canvasErr)
			}
			if lightboxErr != nil || lightbox.Outcome != PreviewReady || lightbox.Image == nil || lightbox.Image.Bounds().Size() != image.Pt(3840, 3840) || !lightbox.ViewOnly || lightbox.ThumbnailOnly {
				t.Fatalf("Lightbox did not render 3840px view-only original: %+v, %v", lightbox, lightboxErr)
			}
			calls := 0
			nativePixels := image.NewGray(image.Rect(0, 0, 3840, 3840))
			selected, err := s.LookupLightboxRenditionWithDecoder(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint,
				func(_ context.Context, _ []byte, w, h, orientation int) image.Image {
					calls++
					if w != 3840 || h != 3840 || orientation != 1 {
						t.Fatalf("native admission = %d x %d, orientation %d", w, h, orientation)
					}
					return nativePixels
				})
			if err != nil || calls != 1 || selected.Image != nativePixels || !selected.ViewOnly {
				t.Fatalf("linked original did not use native decoder on verified bytes: calls=%d result=%+v err=%v", calls, selected, err)
			}
			selected, err = s.LookupLightboxRenditionWithDecoder(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint,
				func(context.Context, []byte, int, int, int) image.Image {
					return image.NewGray(image.Rect(0, 0, 1, 1))
				})
			if err != nil || selected.Image == nil || selected.Image.Bounds() != nativePixels.Bounds() || !selected.ViewOnly {
				t.Fatalf("wrong native dimensions did not fall back to portable decode: %+v / %v", selected, err)
			}
			assertPassiveMiss()
		})
	}
}
