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
				if canvas.Image != nil || lightbox.Image != nil {
					t.Fatal("over-axis original was decoded")
				}
				return
			}
			if canvasErr != nil || canvas.Outcome != PreviewReady || canvas.Image == nil || canvas.Image.Bounds().Size() != image.Pt(2048, 2048) {
				t.Fatalf("Canvas did not render 2048px: %+v, %v", canvas, canvasErr)
			}
			if lightboxErr != nil || lightbox.Outcome != PreviewReady || lightbox.Image == nil || lightbox.Image.Bounds().Size() != image.Pt(3840, 3840) || !lightbox.ViewOnly || lightbox.ThumbnailOnly {
				t.Fatalf("Lightbox did not render 3840px view-only original: %+v, %v", lightbox, lightboxErr)
			}
			assertPassiveMiss()
		})
	}
}
