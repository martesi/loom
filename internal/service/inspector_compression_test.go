//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"loom/internal/media"
	"loom/internal/store"
)

func TestInspectorCompressionRejectsOriginalChangedDuringEncode(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replace bool
	}{{"copy", false}, {"replace", true}} {
		t.Run(tc.name, func(t *testing.T) {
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

func TestInspectorCompressionPublishesLargeOutput(t *testing.T) {
	// Incompressible RGB pixels keep this real PNG above the clipboard's
	// 50 MiB limit without any padding, extra metadata, or malformed chunks.
	pixels := image.NewRGBA(image.Rect(0, 0, 4200, 4200))
	random := rand.NewChaCha8([32]byte{1})
	if _, err := random.Read(pixels.Pix); err != nil {
		t.Fatal(err)
	}
	for offset := 3; offset < len(pixels.Pix); offset += 4 {
		pixels.Pix[offset] = 255
	}
	large := filepath.Join(t.TempDir(), "large.png")
	f, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := errors.Join(encoder.Encode(f, pixels), f.Close()); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(large); err != nil || info.Size() <= 50<<20 {
		t.Fatalf("fixture is not over 50 MiB: %v / %v", info, err)
	} else {
		t.Logf("encoded PNG: %d bytes", info.Size())
	}
	wantLarge, err := hashImportFile(large)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name    string
		replace bool
	}{{"copy", false}, {"replace", true}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			original := filepath.Join(root, "original.png")
			var small bytes.Buffer
			if err := png.Encode(&small, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(original, small.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			repo, err := store.Bootstrap(root)
			if err != nil {
				t.Fatal(err)
			}
			defer repo.Close()
			if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			rows, err := repo.ListImages()
			if err != nil || len(rows) != 1 {
				t.Fatalf("registered original: %v / %v", rows, err)
			}
			row := rows[0]
			asset := LibraryRow{ID: row.ID, FilePath: row.FilePath, SourceRevision: row.SourceRevision, SourceFingerprint: row.SourceFingerprint}
			copyTarget := filepath.Join(root, "original (2).png")
			occupied := filepath.Join(root, "original (1).png")
			if !tc.replace {
				if err := os.WriteFile(occupied, []byte("external file"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			ids, err := compressInspectorMedia(t.Context(), root, asset, MediaTranscodeRequest{TargetExt: ".png"}, tc.replace,
				func(_ context.Context, _, dest string, _ media.TranscodeOptions) error {
					input, err := os.Open(large)
					if err != nil {
						return err
					}
					defer input.Close()
					out, err := os.Create(dest)
					if err != nil {
						return err
					}
					_, err = io.Copy(out, input)
					return errors.Join(err, out.Close())
				})
			if err != nil || len(ids) != 1 || (ids[0] == asset.ID) != tc.replace {
				t.Fatalf("large compression failed: ids=%v err=%v", ids, err)
			}
			target := copyTarget
			if tc.replace {
				target = original
			} else if got, err := os.ReadFile(occupied); err != nil || string(got) != "external file" {
				t.Fatalf("Copy overwrote existing file: %s / %v", got, err)
			}
			if published, err := repo.GetImageByID(ids[0]); err != nil || published.FilePath != target {
				t.Fatalf("target not registered: %v / %v", published, err)
			}
			assertLarge := func() {
				t.Helper()
				if got, err := hashImportFile(target); err != nil || got != wantLarge {
					t.Fatalf("published bytes differ: %s / %v", got, err)
				}
			}
			assertOriginal := func() {
				t.Helper()
				if got, err := os.ReadFile(original); err != nil || !bytes.Equal(got, small.Bytes()) {
					t.Fatalf("original changed: %d bytes / %v", len(got), err)
				}
			}
			assertLarge()
			if !tc.replace {
				assertOriginal()
			}
			if _, err := (&UndoService{}).Undo(root); err != nil {
				t.Fatal(err)
			}
			assertOriginal()
			if !tc.replace {
				if _, err := os.Stat(copyTarget); !os.IsNotExist(err) {
					t.Fatalf("undo left large copy: %v", err)
				}
			}
			if _, err := (&UndoService{}).Redo(root); err != nil {
				t.Fatal(err)
			}
			assertLarge()
		})
	}
}

func TestCompressedCopyCleansUpShortStage(t *testing.T) {
	root, asset := lightboxExportFixture(t)
	repo, unlock, err := openOperationRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	defer repo.Close()
	data := []byte("encoded output")
	ids, err := publishCompressedCopy(t.Context(), repo, asset, "compressed.png", bytes.NewReader(data[:5]),
		int64(len(data)), fmt.Sprintf("%x", sha256.Sum256(data)))
	if !errors.Is(err, io.ErrShortWrite) || len(ids) != 0 {
		t.Fatalf("short stream accepted: ids=%v err=%v", ids, err)
	}
	if _, err := os.Stat(filepath.Join(root, "compressed.png")); !os.IsNotExist(err) {
		t.Fatalf("short stream left a published file: %v", err)
	}
	assertNoCompressedCopyHistory(t, repo)
}

func assertNoCompressedCopyHistory(t *testing.T, repo *store.Repo) {
	t.Helper()
	for _, table := range []string{"import_batch_intents", "import_file_ownership", "operation_log"} {
		var count int
		if err := repo.DB.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("short stream left changes in %s: %d / %v", table, count, err)
		}
	}
	anchors, err := os.ReadDir(filepath.Join(repo.Path, ".loom", "import-anchors"))
	if err != nil || len(anchors) != 0 {
		t.Fatalf("short stream left an anchor: %v / %v", anchors, err)
	}
}

// Cancel at commit's verification fence, after publication and after the
// first post-publication check has allowed commit verification to proceed.
type compressionCommitCancelContext struct {
	context.Context
	target          string
	cancel          func()
	publishedChecks int
}

func (ctx *compressionCommitCancelContext) Err() error {
	if _, err := os.Stat(ctx.target); err == nil {
		ctx.publishedChecks++
		if ctx.publishedChecks == 2 {
			ctx.cancel()
		}
	}
	return ctx.Context.Err()
}

func TestCompressedCopyRollsBackCancelledPublication(t *testing.T) {
	for _, name := range []string{"remove owned copy", "keep external replacement"} {
		t.Run(name, func(t *testing.T) {
			root, asset := lightboxExportFixture(t)
			repo, unlock, err := openOperationRepo(root)
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()
			defer repo.Close()
			target := filepath.Join(root, "compressed.png")
			base, cancel := context.WithCancel(t.Context())
			defer cancel()
			const external = "external replacement"
			ctx := &compressionCommitCancelContext{Context: base, target: target, cancel: func() {
				if name == "keep external replacement" {
					if err := os.Remove(target); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(target, []byte(external), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				cancel()
			}}
			data := []byte("encoded output")
			ids, err := publishCompressedCopy(ctx, repo, asset, filepath.Base(target), bytes.NewReader(data),
				int64(len(data)), fmt.Sprintf("%x", sha256.Sum256(data)))
			if !errors.Is(err, context.Canceled) || len(ids) != 0 || ctx.publishedChecks < 2 {
				t.Fatalf("cancel allowed a published copy to commit: ids=%v checks=%d err=%v", ids, ctx.publishedChecks, err)
			}
			if name == "keep external replacement" {
				if got, err := os.ReadFile(target); err != nil || string(got) != external {
					t.Fatalf("recovery touched external replacement: %q / %v", got, err)
				}
			} else if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatalf("recovery left the owned publication: %v", err)
			}
			assertNoCompressedCopyHistory(t, repo)
		})
	}
}
