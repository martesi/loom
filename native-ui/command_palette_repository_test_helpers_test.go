package nativeui

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/repoapp"
	"loom/internal/store"
)

type paletteWorkspaceAsset struct {
	name       string
	pairedWith string
	tags       []string
	archived   bool
	trashed    bool
	missing    bool
}

func loadPaletteWorkspace(t *testing.T, name string, fixtures []paletteWorkspaceAsset) (*WorkspaceData, map[string]int64) {
	t.Helper()
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(repositoryPath, 0o755); err != nil {
		t.Fatal(err)
	}
	for index, fixture := range fixtures {
		assetPath := filepath.Join(repositoryPath, fixture.name)
		if err := os.MkdirAll(filepath.Dir(assetPath), 0o755); err != nil {
			t.Fatal(err)
		}
		writePNG(t, assetPath, color.RGBA{R: uint8(40 + index*25), A: 255})
	}
	repository, err := store.Bootstrap(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	images, err := repository.ListImages()
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	imageIDs := make(map[string]int64, len(images))
	for _, image := range images {
		imageIDs[filepath.Base(image.FilePath)] = image.ID
		imageIDs[image.FilePath] = image.ID
	}
	for _, fixture := range fixtures {
		id := imageIDs[filepath.Base(fixture.name)]
		if id == 0 {
			_ = repository.Close()
			t.Fatalf("fixture image %q was not registered", fixture.name)
		}
		if fixture.archived {
			if err := repository.SetArchived(id, true); err != nil {
				_ = repository.Close()
				t.Fatal(err)
			}
		}
		if fixture.trashed {
			if err := repository.SetTrashed(id, true); err != nil {
				_ = repository.Close()
				t.Fatal(err)
			}
		}
		for _, tagName := range fixture.tags {
			tagID, err := repository.FindOrCreateTag(tagName)
			if err != nil {
				_ = repository.Close()
				t.Fatalf("create fixture tag %q: %v", tagName, err)
			}
			if _, err := repository.AddImageTag(id, tagID); err != nil {
				_ = repository.Close()
				t.Fatalf("attach fixture tag %q to %q: %v", tagName, fixture.name, err)
			}
		}
		if fixture.pairedWith != "" {
			_, err := repository.DB.Exec(`INSERT INTO relationships (source_image_id, derived_image_id) VALUES (?, ?)`, imageIDs[fixture.pairedWith], id)
			if err != nil {
				_ = repository.Close()
				t.Fatalf("pair fixture images %q and %q: %v", fixture.pairedWith, fixture.name, err)
			}
		}
	}
	canonicalPath := repository.Path
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		if fixture.missing {
			if err := os.Remove(filepath.Join(canonicalPath, fixture.name)); err != nil {
				t.Fatalf("remove missing fixture %q: %v", fixture.name, err)
			}
		}
	}
	workspace, err := LoadWorkspace(repoapp.Repository{Path: canonicalPath, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return workspace, imageIDs
}
