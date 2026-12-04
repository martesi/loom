package main

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"loom/internal/store"
)

func TestLoomAdapterCopiesAndLoadsRealServiceRenditionsAndGeometry(t *testing.T) {
	source := t.TempDir()
	ids := make([]int64, 2)
	for i := range ids {
		path := filepath.Join(source, "fixture-"+itoa(i)+".png")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, fixtureImage(i+30)); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := store.Bootstrap(source)
	if err != nil {
		t.Fatal("initialize synthetic Loom repository")
	}
	if _, err := repo.RegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal("register synthetic images")
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 2 {
		_ = repo.Close()
		t.Fatalf("registered image count = %d, error=%v", len(images), err)
	}
	for i, img := range images {
		ids[i] = img.ID
		if _, err := repo.DB.Exec(`UPDATE images SET canvas_x = ?, canvas_y = ?, canvas_w = ?, canvas_h = ? WHERE id = ?`, 120+i*210, 240+i*80, 180+i*10, 130+i*5, img.ID); err != nil {
			_ = repo.Close()
			t.Fatal("set synthetic geometry")
		}
	}
	if _, err := repo.DB.Exec(`INSERT INTO relationships (source_image_id, derived_image_id, pairing_order) VALUES (?, ?, 1)`, ids[0], ids[1]); err != nil {
		_ = repo.Close()
		t.Fatal("create synthetic relationship")
	}
	if err := repo.SetSetting("canvas_viewport", `{"x":17,"y":29,"zoom":0.05}`); err != nil {
		_ = repo.Close()
		t.Fatal("set synthetic viewport")
	}
	if err := repo.Close(); err != nil {
		t.Fatal("close synthetic repository")
	}

	board, err := loadLoomBoard(source)
	if err != nil {
		t.Fatalf("load from disposable repository copy: %v", err)
	}
	defer board.cleanup()
	if len(board.images) != 2 || len(board.edges) != 1 {
		t.Fatalf("loaded image/link counts = %d/%d, want 2/1", len(board.images), len(board.edges))
	}
	if board.geometry[0] != (cardGeometry{x: 120, y: 240, w: 180, h: 130}) || board.geometry[1] != (cardGeometry{x: 330, y: 320, w: 190, h: 135}) {
		t.Fatalf("loaded geometry = %v, want source geometry", board.geometry)
	}
	if board.zoom != .05 || board.x != 17 || board.y != 29 {
		t.Fatalf("loaded viewport = (%v,%v,%v), want (17,29,.05)", board.x, board.y, board.zoom)
	}
	if !slices.Equal(board.edges, []edge{{0, 1}}) {
		t.Fatalf("loaded links = %v, want [{0 1}]", board.edges)
	}
	if board.thumbnailFallbacks != 0 || board.geometryFallbacks != 0 {
		t.Fatalf("unexpected adapter fallbacks: thumbnails=%d geometry=%d", board.thumbnailFallbacks, board.geometryFallbacks)
	}

	originalRepo, err := store.Bootstrap(source)
	if err != nil {
		t.Fatal("reopen original synthetic repository")
	}
	defer originalRepo.Close()
	originalImages, err := originalRepo.ListImages()
	if err != nil || originalImages[0].FilePath != images[0].FilePath {
		t.Fatalf("source DB path was modified: error=%v", err)
	}
	thumbs, err := os.ReadDir(filepath.Join(source, ".loom", "thumbs"))
	if err != nil || len(thumbs) != 0 {
		t.Fatalf("source thumb cache changed: files=%d error=%v", len(thumbs), err)
	}
}
