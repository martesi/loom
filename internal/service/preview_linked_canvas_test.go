//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLinkedCanvasGeneratesColdBaselineAndPromotedPixelsOnlyForCanvas(t *testing.T) {
	s, row, _, target := linkedLightboxTestSource(t)
	defer s.CloseError()
	base := PreviewRequest{ImageID: row.ID, Tier: 320, RequestID: 7, Version: 4}
	promoted := base
	promoted.Tier, promoted.RequestID = 2048, 8
	check := func(request PreviewRequest, size image.Point) {
		t.Helper()
		got, err := s.LookupCanvasRendition(t.Context(), request)
		if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds().Size() != size ||
			got.ImageID != row.ID || got.RequestID != request.RequestID || got.Version != request.Version ||
			got.Tier != request.Tier || got.Animation != nil || got.ViewOnly {
			t.Fatalf("Canvas %d: wanted %v, got %+v / %v", request.Tier, size, got, err)
		}
		if c := color.RGBAModel.Convert(got.Image.At(0, 0)).(color.RGBA); c.R != 220 || c.B != 0 || c.A != 255 {
			t.Fatalf("selected a different source: %v", c)
		}
	}
	check(base, image.Pt(320, 240))
	check(promoted, image.Pt(1000, 750))
	for _, request := range []PreviewRequest{base, promoted} {
		for _, lookup := range []func(context.Context, PreviewRequest) (PreviewResult, error){
			s.Lookup, s.LookupRendition, s.LookupPosterRendition,
		} {
			if got, _ := lookup(t.Context(), request); got.Image != nil {
				t.Fatal("Canvas generation leaked to passive cache, generic or Assets lookup")
			}
		}
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	token := previewRevision(row.FilePath, info.Size(), info.ModTime(), row.SourceRevision)
	legacy, err := previewCacheName(row.ID, promoted.Tier, token)
	if err != nil {
		t.Fatal(err)
	}
	legacy = filepath.Join(s.inner.repo.Path, legacy)
	if err := os.WriteFile(legacy, previewFixture(t), 0600); err != nil {
		t.Fatal(err)
	}
	if cached, err := s.LookupPosterRendition(t.Context(), promoted); err != nil || cached.Image == nil ||
		cached.Image.Bounds().Size() != image.Pt(75, 100) {
		t.Fatalf("ordinary poster did not retain existing cache behavior: %+v / %v", cached, err)
	}
	check(promoted, image.Pt(1000, 750))
	if got, err := s.LookupCanvasRendition(t.Context(), PreviewRequest{ImageID: row.ID, Tier: 4096}); got.Image != nil || !errors.Is(err, errInvalidPreviewFile) {
		t.Fatalf("unsupported tier was admitted: %+v / %v", got, err)
	}
}

func TestLinkedCanvasRejectsCancellationAndSameStatTargetChanges(t *testing.T) {
	for _, change := range []string{"cancel", "retarget-link", "same-stat-target", "same-stat-bytes"} {
		t.Run(change, func(t *testing.T) {
			s, row, link, target := linkedLightboxTestSource(t)
			defer s.CloseError()
			before, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			changed := false
			s.inner.root.afterOpen = func() {
				if changed {
					return
				}
				changed = true
				dst := target
				switch change {
				case "cancel":
					cancel()
					return
				case "retarget-link":
					dst = filepath.Join(filepath.Dir(target), "retarget.png")
					if err := os.Remove(link); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(dst, link); err != nil {
						t.Fatal(err)
					}
				case "same-stat-target":
					if err := os.Rename(target, target+".old"); err != nil {
						t.Fatal(err)
					}
				case "same-stat-bytes":
					data = bytes.Clone(data)
					data[len(data)-8] ^= 1
				}
				if err := os.WriteFile(dst, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(dst, before.ModTime(), before.ModTime()); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.LookupCanvasRendition(ctx, PreviewRequest{ImageID: row.ID, Tier: 2048})
			if !changed || got.Outcome == PreviewReady || got.Image != nil {
				t.Fatalf("mutation %s reached published Canvas pixels: %+v / %v", change, got, err)
			}
			if change == "cancel" && (got.Outcome != PreviewCanceled || !errors.Is(err, context.Canceled)) {
				t.Fatalf("cancellation outcome: %+v / %v", got, err)
			}
		})
	}
}

func TestVerifiedLinkedStillRechecksBytesAfterDecode(t *testing.T) {
	s, row, _, target := linkedLightboxTestSource(t)
	defer s.CloseError()
	req := PreviewRequest{ImageID: row.ID, Tier: 2048}
	link, err := s.inner.snapshotLightboxLink(t.Context(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	decoded := false
	err = s.inner.withVerifiedLinkedStill(t.Context(), req, link, scannedPNGByteLimit, func(data []byte) error {
		decoded = true
		replace := bytes.Clone(data)
		replace[len(data)-8] ^= 1
		if err := os.WriteFile(target, replace, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(target, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		return nil
	})
	if !decoded || !errors.Is(err, errPreviewSnapshotStale) {
		t.Fatalf("same inode, size and mtime changed after decode: decoded=%t, err=%v", decoded, err)
	}
}

func TestLinkedCanvasWaitReleasesSessionAdmission(t *testing.T) {
	for _, cancelWaiting := range []bool{false, true} {
		name := "next-window-progresses"
		if cancelWaiting {
			name = "cancel-while-waiting"
		}
		t.Run(name, func(t *testing.T) {
			s, row, _, _ := linkedLightboxTestSource(t)
			defer s.CloseError()
			linkedCanvasDecodeSlot <- struct{}{}
			slotHeld := true
			releaseSlot := func() {
				if slotHeld {
					<-linkedCanvasDecodeSlot
					slotHeld = false
				}
			}
			defer releaseSlot()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			type response struct {
				result PreviewResult
				err    error
			}
			done := make(chan response, 1)
			go func() {
				got, err := s.LookupCanvasRendition(ctx, PreviewRequest{ImageID: row.ID, Tier: 2048})
				done <- response{got, err}
			}()
			// Exceed the native short-retry window; this lookup must stay pending.
			select {
			case out := <-done:
				t.Fatalf("occupied decoder finished prematurely: %+v / %v", out.result, out.err)
			case <-time.After(200 * time.Millisecond):
			}
			if len(s.inner.slots) != 0 {
				t.Fatal("queued linked decoder retained a session admission")
			}
			if cancelWaiting {
				cancel()
			} else {
				releaseSlot()
			}
			select {
			case out := <-done:
				if cancelWaiting {
					if out.result.Outcome != PreviewCanceled || !errors.Is(out.err, context.Canceled) || out.result.Image != nil {
						t.Fatalf("canceled wait published pixels: %+v / %v", out.result, out.err)
					}
				} else if out.err != nil || out.result.Outcome != PreviewReady || out.result.Image == nil {
					t.Fatalf("next linked window did not get its rendition: %+v / %v", out.result, out.err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("queued linked decoder did not resolve")
			}
		})
	}
}

func TestLinkedCanvasReusesSufficientWarmTierWithoutTarget(t *testing.T) {
	s, row, _, target := linkedLightboxTestSource(t)
	defer s.CloseError()
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	req := PreviewRequest{ImageID: row.ID, Tier: 2048}
	token := previewRevision(row.FilePath, info.Size(), info.ModTime(), row.SourceRevision)
	path, err := previewCacheName(row.ID, req.Tier, token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.inner.repo.DB.Exec("UPDATE images SET width = 1000, height = 750 WHERE id = ?", row.ID); err != nil {
		t.Fatal(err)
	}
	var encoded bytes.Buffer
	if err := encodeStillPreviewWebP(t.Context(), &encoded, image.NewRGBA(image.Rect(0, 0, 1000, 750))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.inner.repo.Path, path), encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	// The occupied decoder slot would make any new linked decode return Busy.
	// A complete warm rendition bypasses generation entirely.
	linkedCanvasDecodeSlot <- struct{}{}
	defer func() { <-linkedCanvasDecodeSlot }()
	check := func() {
		t.Helper()
		got, err := s.LookupCanvasRendition(t.Context(), req)
		if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds().Size() != image.Pt(1000, 750) {
			t.Fatalf("sufficient cache depended on decoding the target: %+v / %v", got, err)
		}
	}
	check()
	if err := os.Rename(target, target+".unavailable"); err != nil {
		t.Fatal(err)
	}
	check()
}
