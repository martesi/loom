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
	"testing"

	"loom/internal/store"
)

func TestLightboxPlatformDecoderRejectsStaleSource(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "wide.jpg")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, image.NewGray(image.Rect(0, 0, 4200, 500)), nil); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.RegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("scan: %v", err)
	}
	row := rows[0]
	s, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-s.Close() }()
	request := PreviewRequest{ImageID: row.ID, Tier: 640}
	// Use the catalog path, not a temporary-directory alias on Windows.
	calls := 0
	got, err := s.LookupLightboxRenditionWithDecoder(t.Context(), request, row.FilePath, row.SourceRevision+1, row.SourceFingerprint, func(context.Context, []byte, int, int, int) image.Image { calls++; return nil })
	if calls != 0 || err == nil || got.Image != nil {
		t.Fatal("stale selection reached platform decoder")
	}
	got, err = s.LookupLightboxRenditionWithDecoder(t.Context(), request, row.FilePath, row.SourceRevision, row.SourceFingerprint, func(ctx context.Context, data []byte, w, h, o int) image.Image {
		calls++
		if ctx.Err() != nil || w != 4200 || h != 500 || o != 1 {
			t.Errorf("unchecked config: %dx%d orientation=%d", w, h, o)
		}
		before, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		clone := append([]byte(nil), data...)
		clone[len(clone)-8] ^= 1
		if err := os.WriteFile(file, clone, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, before.ModTime(), before.ModTime()); err != nil {
			t.Fatal(err)
		}
		return image.NewRGBA(image.Rect(0, 0, w, h))
	})
	if calls != 1 || err == nil || got.Image != nil || got.Outcome == PreviewReady {
		t.Fatalf("replacement not rejected: calls=%d outcome=%v err=%v", calls, got.Outcome, err)
	}
}

func TestLightboxPlatformDecoderReadsVerifiedLinkedOriginal(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "wide.jpg")
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewGray(image.Rect(0, 0, 4200, 500)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.RegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("scan: %d / %v", len(rows), err)
	}
	row := rows[0]
	target := filepath.Join(dir, "original-media")
	if err := os.Rename(file, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, file); err != nil {
		t.Skipf("native symlinks unavailable: %v", err)
	}
	s, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	want := image.Rect(0, 0, 4200, 500)
	calls := 0
	got, err := s.LookupLightboxRenditionWithDecoder(t.Context(), PreviewRequest{ImageID: row.ID, Tier: 640},
		row.FilePath, row.SourceRevision, row.SourceFingerprint,
		func(_ context.Context, data []byte, width, height, orientation int) image.Image {
			calls++
			if !bytes.Equal(data, encoded.Bytes()) || image.Pt(width, height) != want.Size() || orientation != 1 {
				t.Fatalf("linked decoder input differs from the registered original: %dx%d orientation=%d", width, height, orientation)
			}
			decoded, decodeErr := jpeg.Decode(bytes.NewReader(data))
			if decodeErr != nil {
				t.Fatal(decodeErr)
			}
			return decoded
		})
	if err != nil || calls != 1 || got.Outcome != PreviewReady || got.Image == nil ||
		got.Image.Bounds() != want || !got.ViewOnly || got.ThumbnailOnly {
		t.Fatalf("verified linked original was not returned at full size: calls=%d result=%+v err=%v", calls, got, err)
	}
}

func TestLightboxPlatformDecoderAdmission(t *testing.T) {
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	dimensioned := func(width, height int) []byte {
		data := bytes.Clone(encoded.Bytes())
		pos := bytes.Index(data, []byte{0xff, 0xc0})
		if pos == -1 {
			t.Fatal("baseline JPEG missing frame header")
		}
		binary.BigEndian.PutUint16(data[pos+5:], uint16(height))
		binary.BigEndian.PutUint16(data[pos+7:], uint16(width))
		return data
	}
	profiled := dimensioned(4200, 500)
	marker := append([]byte{0xff, 0xe2, 0, 16}, []byte("ICC_PROFILE\x00")...)
	marker = append(marker, 1, 1)
	profiled = bytes.Join([][]byte{profiled[:2], marker, profiled[2:]}, nil)
	overBytes := make([]byte, scannedPNGByteLimit+1)
	copy(overBytes, dimensioned(4200, 500))
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name string
		data []byte
		ctx  context.Context
	}{
		{"small", dimensioned(800, 600), t.Context()},
		{"above-byte-budget", overBytes, t.Context()},
		{"above-pixel-budget", dimensioned(6001, 4000), t.Context()},
		{"above-axis-budget", dimensioned(8193, 512), t.Context()},
		{"embedded-profile", profiled, t.Context()},
		{"cancelled", dimensioned(4200, 500), cancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tryLargeLightboxJPEG(tc.ctx, tc.data, func(context.Context, []byte, int, int, int) image.Image {
				t.Fatal("input reached platform decoder")
				return nil
			})
			if got != nil {
				t.Fatal("refused input returned pixels")
			}
		})
	}
}
