//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPickerCopyLookupKeepsVerifiedWarmCache(t *testing.T) {
	root, id, path, _ := ownedPickerCopyFixture(t)
	cache, revision := seedPickerCopyWarmCache(t, root, id, path, 1, previewFixture(t))
	fixture := previewFixture(t)
	s, err := OpenPreviewSession(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	if runtime.GOOS == "windows" {
		ordinary, err := s.Lookup(t.Context(), PreviewRequest{ImageID: id, Tier: 640})
		if ordinary.Outcome != PreviewFailed || !errors.Is(err, errInvalidPreviewFile) {
			t.Fatalf("ordinary Windows cache accepted the managed two-link source: %+v / %v", ordinary, err)
		}
	}
	result, handled, err := s.lookupPickerCopyPNG(t.Context(), PreviewRequest{ImageID: id, Tier: 640}, func(context.Context, []byte, int, int) ([]byte, error) {
		t.Fatal("Picker Copy reopened the encoder for a verified warm cache")
		return nil, nil
	})
	current, readErr := os.ReadFile(cache)
	if !handled || err != nil || readErr != nil || result.Outcome != PreviewReady ||
		result.Image == nil || result.Revision != revision || !bytes.Equal(fixture, current) {
		t.Fatalf("warm Picker Copy lookup: %+v handled=%t / %v / %v", result, handled, err, readErr)
	}
}

func TestPickerCopyLookupRejectsChangedContentsAfterEncode(t *testing.T) {
	root, id, path, _ := ownedPickerCopyFixture(t)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := OpenPreviewSession(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	result, handled, err := s.lookupPickerCopyPNG(t.Context(), PreviewRequest{ImageID: id, Tier: 640}, func(_ context.Context, input []byte, _, _ int) ([]byte, error) {
		if !bytes.Equal(input, original) {
			t.Fatal("encoder did not receive the exact bytes from the proven descriptor")
		}
		edited := scannedPNGPixel(t, color.RGBA{R: 240, A: 255})
		if len(edited) != len(original) {
			t.Fatal("edit fixture did not preserve the source size")
		}
		if err := os.WriteFile(path, edited, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
			t.Fatal(err)
		}
		return previewFixture(t), nil
	})
	if !handled || !errors.Is(err, errPreviewSnapshotStale) || result.Outcome != PreviewMiss || result.Image != nil {
		t.Fatalf("post-encode proof accepted changed Picker Copy: %+v handled=%t / %v", result, handled, err)
	}
}

func TestPickerCopyLookupRejectsCorruptCacheWithoutEncoding(t *testing.T) {
	root, id, path, _ := ownedPickerCopyFixture(t)
	seedPickerCopyWarmCache(t, root, id, path, 1, []byte("plain text, not WebP"))
	s, err := OpenPreviewSession(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	result, handled, err := s.lookupPickerCopyPNG(t.Context(), PreviewRequest{ImageID: id, Tier: 640}, func(context.Context, []byte, int, int) ([]byte, error) {
		t.Fatal("corrupt cache triggered an encoder fallback")
		return nil, nil
	})
	if !handled || err == nil || result.Outcome != PreviewFailed || result.Image != nil {
		t.Fatalf("corrupt cache was not kept as a failure: %+v handled=%t / %v", result, handled, err)
	}
}

func TestPickerCopyThumbnailRejectsCorruptManagedCache(t *testing.T) {
	root, id, path, _ := ownedPickerCopyFixture(t)
	seedPickerCopyWarmCacheTier(t, root, id, path, 1, 320, []byte("not a valid WebP"))
	session, err := OpenPreviewSession(root)
	if err != nil {
		t.Fatal(err)
	}
	defer session.CloseError()
	request := PreviewRequest{ImageID: id, Tier: 320}
	result, handled, err := session.lookupPickerCopyPNG(t.Context(), request, func(context.Context, []byte, int, int) ([]byte, error) {
		t.Fatal("managed poster corruption triggered an encoder")
		return nil, nil
	})
	if !handled || result.Outcome != PreviewFailed || err == nil || result.Image != nil {
		t.Fatalf("invalid thumbnail cache returned pixels or hid the failure: %+v / %v", result, err)
	}
}

func TestPickerCopyThumbnailRejectsModifiedManagedFile(t *testing.T) {
	root, id, path, _ := ownedPickerCopyFixture(t)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	modified := scannedPNGPixel(t, color.RGBA{R: 240, A: 255})
	if int64(len(modified)) != before.Size() {
		t.Fatal("fixture must change the contents but preserve source length")
	}
	if err := os.WriteFile(path, modified, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	session, err := OpenPreviewSession(root)
	if err != nil {
		t.Fatal(err)
	}
	defer session.CloseError()
	result, handled, err := session.lookupPickerCopyPNG(t.Context(), PreviewRequest{ImageID: id, Tier: 320}, func(context.Context, []byte, int, int) ([]byte, error) {
		t.Fatal("managed file failed provenance but reached the encoder")
		return nil, nil
	})
	if !handled || result.Outcome != PreviewMiss || err == nil || result.Image != nil {
		t.Fatalf("modified thumbnail source was eligible: %+v / %v", result, err)
	}
}

func seedPickerCopyWarmCache(t *testing.T, root string, id int64, path string, rev int64, data []byte) (string, string) {
	t.Helper()
	return seedPickerCopyWarmCacheTier(t, root, id, path, rev, 640, data)
}

func seedPickerCopyWarmCacheTier(t *testing.T, root string, id int64, path string, rev int64, tier int, data []byte) (string, string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	revision := previewRevision(path, info.Size(), info.ModTime(), rev)
	name, err := previewCacheName(id, tier, revision)
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(root, name)
	if err := os.WriteFile(cache, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return cache, revision
}
