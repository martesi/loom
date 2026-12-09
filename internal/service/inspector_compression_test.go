//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"loom/internal/media"
)

func TestInspectorCompressionRejectsOriginalChangedDuringEncode(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replace bool
	}{{"copy", false}, {"replace", true}} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.replace && !InspectorReplacementSupported() {
				t.Skip("guarded replacement is Windows-only")
			}
			testInspectorCompressionRejectsChangedSource(t, tc.replace)
		})
	}
}

func testInspectorCompressionRejectsChangedSource(t *testing.T, replace bool) {
	t.Helper()
	repoPath, asset := lightboxExportFixture(t)
	original, err := os.ReadFile(asset.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(asset.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	encoded := false
	ids, err := compressInspectorMedia(t.Context(), repoPath, asset, MediaTranscodeRequest{TargetExt: ".jpg"}, replace,
		func(_ context.Context, staged, output string, _ media.TranscodeOptions) error {
			data, err := os.ReadFile(staged)
			if err != nil || !bytes.Equal(data, original) {
				t.Fatalf("encoder did not receive the verified copy: %v", err)
			}
			// Change the same file without a rescan, size change, or new timestamp.
			if err := os.WriteFile(asset.FilePath, bytes.Repeat([]byte{'x'}, len(original)), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(asset.FilePath, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			encoded = true
			var compressed bytes.Buffer
			if err := jpeg.Encode(&compressed, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
				t.Fatal(err)
			}
			return os.WriteFile(output, compressed.Bytes(), 0o600)
		})
	if !encoded || len(ids) != 0 || !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("compression accepted changed physical source: encoded=%v ids=%v err=%v", encoded, ids, err)
	}
	if _, err := os.Stat(filepath.Join(repoPath, "original.jpg")); !os.IsNotExist(err) {
		t.Fatalf("changed source left an imported file: %v", err)
	}
	rows, listErr := (&LibraryService{}).ListImages(repoPath, LibraryQuery{})
	if listErr != nil || len(rows) != 1 || rows[0].ID != asset.ID || rows[0].SourceRevision != asset.SourceRevision ||
		rows[0].SourceFingerprint != asset.SourceFingerprint {
		t.Fatalf("validation changed the registered source or created another asset: %v / %v", rows, listErr)
	}
}

// Notify the test when the foreground gate's cancellable select is reached.
type inspectorCompressionWaitContext struct {
	context.Context
	armed   atomic.Bool
	waiting chan struct{}
}

func (ctx *inspectorCompressionWaitContext) Done() <-chan struct{} {
	if ctx.armed.Swap(false) {
		close(ctx.waiting)
	}
	return ctx.Context.Done()
}

func TestInspectorCompressionWaitsForPreviewRead(t *testing.T) {
	for _, tc := range []struct {
		name                string
		afterEncode, cancel bool
	}{
		{name: "stage original"},
		{name: "verify encoded copy", afterEncode: true},
		{name: "cancel while waiting for verification", afterEncode: true, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, asset := lightboxExportFixture(t)
			deadline, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			ctx := &inspectorCompressionWaitContext{Context: deadline, waiting: make(chan struct{})}
			held := make(chan func(), 1)
			defer func() {
				select {
				case unlock := <-held:
					unlock()
				default:
				}
			}()
			holdPreview := func() error {
				unlock, ok := tryPreviewReadLocks(context.Background(), path, asset.ID)
				if !ok {
					return errors.New("fixture could not retain the preview read lock")
				}
				held <- unlock
				ctx.armed.Store(true)
				return nil
			}
			if !tc.afterEncode {
				if err := holdPreview(); err != nil {
					t.Fatal(err)
				}
			}
			type result struct {
				ids []int64
				err error
			}
			finished := make(chan result, 1)
			go func() {
				ids, err := compressInspectorMedia(ctx, path, asset, MediaTranscodeRequest{TargetExt: ".jpg"}, false,
					func(_ context.Context, _, output string, _ media.TranscodeOptions) error {
						var jpegBytes bytes.Buffer
						if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
							return err
						}
						if err := os.WriteFile(output, jpegBytes.Bytes(), 0o600); err != nil {
							return err
						}
						if tc.afterEncode {
							return holdPreview()
						}
						return nil
					})
				finished <- result{ids, err}
			}()
			select {
			case <-ctx.waiting:
			case got := <-finished:
				t.Fatalf("foreground compression completed before the preview released: ids=%v error=%v", got.ids, got.err)
			case <-deadline.Done():
				t.Fatal("foreground compression did not reach the repository lock")
			}

			if tc.cancel {
				cancel() // The preview still owns the gate.
			} else {
				(<-held)()
			}
			select {
			case got := <-finished:
				if tc.cancel {
					if len(got.ids) != 0 || !errors.Is(got.err, context.Canceled) {
						t.Fatalf("canceled compression returned ids=%v error=%v", got.ids, got.err)
					}
					return
				}
				if got.err != nil || len(got.ids) != 1 || got.ids[0] == asset.ID {
					t.Fatalf("expected one new asset after the preview released: ids=%v error=%v", got.ids, got.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("compression did not complete after release or cancellation")
			}
		})
	}
}
