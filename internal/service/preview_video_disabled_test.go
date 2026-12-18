//go:build linux || windows

package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestNativeVideoPreviewRejectsEvenWarmCache(t *testing.T) {
	path := t.TempDir()
	file := filepath.Join(path, "clip.mp4")
	if err := os.WriteFile(file, []byte("fixture video"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.RegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("video still belongs in the catalog: %v / %v", images, err)
	}
	video := images[0]
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	token := previewRevision(file, info.Size(), info.ModTime(), video.SourceRevision)
	name, err := previewCacheName(video.ID, 320, token)
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(path, name)
	if err := os.WriteFile(cache, previewFixture(t), 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := OpenPreviewSession(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	req := PreviewRequest{ImageID: video.ID, Tier: 320, IsVideo: true}
	if got, err := session.Lookup(t.Context(), req); err == nil || got.Outcome != PreviewFailed || got.Image != nil {
		t.Fatalf("served an old video preview: %v / %v", got.Outcome, err)
	}
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	encode := func(context.Context, string, string, int, bool) error {
		t.Fatal("queued a new video encode")
		return nil
	}
	if got, err := session.lookupRendition(t.Context(), req, encode); err == nil || got.Image != nil {
		t.Fatalf("cold video generated a preview: %v / %v", got.Outcome, err)
	}
}
