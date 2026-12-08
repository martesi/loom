//go:build linux || windows

package service

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"loom/internal/store"
)

func TestScannedPNGExistingCacheNeverStartsEncoder(t *testing.T) {
	repo, _, id, _, cache := snapshotFixture(t)
	s, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	warm, err := os.ReadFile(cache)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.lookupScannedPNG(t.Context(), PreviewRequest{ImageID: id, Tier: 640}, func(context.Context, []byte, int, int) ([]byte, error) {
		t.Fatal("warm cache hit started the PNG encoder")
		return nil, nil
	})
	after, readErr := os.ReadFile(cache)
	if err != nil || readErr != nil || result.Outcome != PreviewReady || result.Image == nil || !bytes.Equal(warm, after) {
		t.Fatalf("warm lookup changed behavior: %+v, %v, %v", result, err, readErr)
	}
}

func TestScannedPNGRejectsCompressedAncillaryBeforeEncoder(t *testing.T) {
	var small bytes.Buffer
	writer := zlib.NewWriter(&small)
	if _, err := writer.Write([]byte("ordinary note")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct{ name, header string }{
		{"zTXt", "Note\x00\x00"},
		{"iTXt", "Note\x00\x01\x00\x00\x00"},
		{"iCCP", "Profile\x00\x00"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			s, r, path, input := scannedPNGTestSession(t)
			chunk := scannedPNGChunk(fixture.name, append([]byte(fixture.header), small.Bytes()...))
			// Check after IDAT too: validation cannot stop after DecodeConfig.
			tail := len(input) - 12
			updated := append(append(bytes.Clone(input[:tail]), chunk...), input[tail:]...)
			if err := os.WriteFile(path, updated, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := s.inner.repo.ScanAndRegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			result, err := s.lookupScannedPNG(t.Context(), r, func(context.Context, []byte, int, int) ([]byte, error) {
				t.Fatal("compressed ancillary chunk reached the encoder")
				return nil, nil
			})
			if err != errPreviewSnapshotInvalid || result.Outcome != PreviewFailed || result.Image != nil {
				t.Fatalf("compressed ancillary chunk was not refused: %+v, %v", result, err)
			}
		})
	}
}

func TestScannedPNGAcceptsOrdinaryUncompressedMetadata(t *testing.T) {
	input := scannedPNGPixel(t, color.RGBA{G: 240, A: 255})
	const afterIHDR = 33
	withMetadata := append(append(bytes.Clone(input[:afterIHDR]), scannedPNGChunk("tEXt", []byte("Note\x00ordinary note"))...), input[afterIHDR:]...)
	if !admitScannedPNGChunks(withMetadata) || admitScannedPNGChunks(append(withMetadata, 0)) {
		t.Fatal("PNG admission did not distinguish an ordinary complete still from trailing data")
	}
}

func scannedPNGChunk(name string, data []byte) []byte {
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	chunk = append(chunk, name...)
	chunk = append(chunk, data...)
	return binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
}

func TestScannedPNGRefusesManagedImport(t *testing.T) {
	s, r, path, _ := scannedPNGTestSession(t)
	if _, err := s.inner.repo.DB.Exec(`INSERT INTO import_file_ownership
		(image_id, anchor_path, file_identity, sha256, active_file_identity, active_sha256)
		VALUES (?, ?, 'test-identity', 'test-digest', 'test-identity', 'test-digest')`, r.ImageID, path+".anchor"); err != nil {
		t.Fatal(err)
	}
	result, err := s.lookupScannedPNG(t.Context(), r, func(context.Context, []byte, int, int) ([]byte, error) {
		t.Fatal("managed imported image reached the encoder")
		return nil, nil
	})
	if err != errPreviewSnapshotStale || result.Outcome != PreviewMiss || result.Image != nil {
		t.Fatalf("managed imported image was not refused: %+v, %v", result, err)
	}
}

func TestScannedPNGRejectsSameStatReplacementAfterEncode(t *testing.T) {
	s, r, path, input := scannedPNGTestSession(t)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.lookupScannedPNG(t.Context(), r, func(_ context.Context, data []byte, tier, limit int) ([]byte, error) {
		if !bytes.Equal(input, data) || tier != 640 || limit != scannedPNGByteLimit {
			t.Fatal("encoder did not receive the bounded, validated selected content")
		}
		replacement := scannedPNGPixel(t, color.RGBA{R: 240, A: 255})
		if len(input) != len(replacement) {
			t.Fatal("same-stat replacement fixture must preserve size")
		}
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, replacement, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
			t.Fatal(err)
		}
		return previewFixture(t), nil
	})
	if err != errPreviewSnapshotStale || result.Outcome != PreviewMiss || result.Image != nil || result.Revision != "" {
		t.Fatalf("same-stat replacement was not discarded: %+v, %v", result, err)
	}
}

func TestScannedPNGOneEncoderAndCanceledResult(t *testing.T) {
	s, r, _, _ := scannedPNGTestSession(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	type answer struct {
		result PreviewResult
		err    error
	}
	done := make(chan answer, 1)
	output := previewFixture(t)
	go func() {
		result, err := s.lookupScannedPNG(ctx, r, func(ctx context.Context, _ []byte, _, _ int) ([]byte, error) {
			close(started)
			<-ctx.Done()
			// Ignore the cancellation on return; publication must still reject it.
			return output, nil
		})
		done <- answer{result, err}
	}()
	select {
	case <-started:
	case got := <-done:
		t.Fatalf("first encoder never started: %+v, %v", got.result, got.err)
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for encoder")
	}
	result, err := s.lookupScannedPNG(t.Context(), r, func(context.Context, []byte, int, int) ([]byte, error) {
		t.Fatal("second encoder ran while the first held admission")
		return nil, nil
	})
	if err != errPreviewSessionBusy || result.Outcome != PreviewBusy {
		t.Fatalf("concurrent call failed to report busy: %+v, %v", result, err)
	}
	cancel()
	select {
	case got := <-done:
		if !errors.Is(got.err, context.Canceled) || got.result.Outcome != PreviewCanceled || got.result.Image != nil {
			t.Fatalf("cancel did not discard generated pixels: %+v, %v", got.result, got.err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("canceled preview did not drain")
	}
}

func scannedPNGTestSession(t *testing.T) (*PreviewSession, PreviewRequest, string, []byte) {
	t.Helper()
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	path := filepath.Join(repo.Path, "scanned.png")
	input := scannedPNGPixel(t, color.RGBA{G: 240, A: 255})
	if err := os.WriteFile(path, input, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("scan did not register the fixture: %d / %v", len(rows), err)
	}
	s, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.CloseError() })
	return s, PreviewRequest{ImageID: rows[0].ID, Tier: 640}, path, input
}

func scannedPNGPixel(t *testing.T, pixel color.RGBA) []byte {
	t.Helper()
	var data bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, pixel)
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}
