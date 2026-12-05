package nativeui

import (
	"context"
	"image/color"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func addRelatedImageFixture(t *testing.T, repoPath, relatedName string) (int64, int64) {
	t.Helper()
	writePNG(t, filepath.Join(repoPath, relatedName), color.RGBA{R: 60, G: 90, B: 180, A: 255})
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	var sourceID, relatedID int64
	for _, image := range images {
		switch filepath.Base(image.FilePath) {
		case "portrait.png":
			sourceID = image.ID
		case relatedName:
			relatedID = image.ID
		}
	}
	if sourceID <= 0 || relatedID <= 0 || sourceID == relatedID {
		_ = repo.Close()
		t.Fatalf("scanned relationship fixture endpoints = %#v", images)
	}
	if err := repo.SetCanvasPosition(sourceID, 80, 80); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if _, err := repo.LinkSource(sourceID, relatedID); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return sourceID, relatedID
}
