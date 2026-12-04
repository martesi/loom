package main

import (
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"
	"loom/internal/service"
	"loom/internal/store"
)

type adapterStage string

func (stage adapterStage) Error() string { return string(stage) }

type adapterFailure struct {
	stage string
	count int
}

func (failure adapterFailure) Error() string {
	if failure.count > 0 {
		return fmt.Sprintf("%s (aggregate count %d)", failure.stage, failure.count)
	}
	return failure.stage
}

func loadLoomBoard(sourcePath string) (*board, error) {
	copyPath, cleanup, err := copyLoomRepository(sourcePath)
	if err != nil {
		return nil, err
	}
	failed := true
	defer func() {
		if failed {
			cleanup()
		}
	}()
	if err := remapCopiedImagePaths(sourcePath, copyPath); err != nil {
		return nil, err
	}
	imageService := &service.ImageService{}
	data, err := imageService.LoadCanvas(copyPath)
	if err != nil {
		return nil, adapterStage("load-canvas")
	}
	snapshot, err := imageService.GetLayoutSnapshot(copyPath)
	if err != nil {
		return nil, adapterStage("layout-snapshot")
	}
	if len(data.Images) == 0 {
		return nil, adapterStage("empty-repository")
	}
	geometryByID := make(map[int64]service.GeometryUpdate, len(snapshot.Images))
	for _, row := range snapshot.Images {
		geometryByID[row.ID] = row.Geometry
	}
	b := &board{
		images:       make([]*ui.Bitmap, 0, len(data.Images)),
		geometry:     make([]cardGeometry, 0, len(data.Images)),
		selected:     make(map[int]bool),
		selectedEdge: -1,
		linkFrom:     -1,
		cleanup:      cleanup,
		zoom:         0.05,
	}
	indexByID := make(map[int64]int, len(data.Images))
	for index, info := range data.Images {
		if info.Missing {
			return nil, adapterStage("missing-source")
		}
		bitmap, fallback, err := loadLoomBitmap(info.ThumbURL, info.PreviewURL)
		if err != nil {
			return nil, adapterStage("rendition")
		}
		if fallback {
			b.thumbnailFallbacks++
		}
		layout := geometryByID[info.ID]
		box := cardGeometry{
			x: float32(index % columns * (cardW + gapX)),
			y: float32(index / columns * (cardH + gapY)),
			w: 150,
			h: 110,
		}
		if layout.X != nil && layout.Y != nil {
			box.x, box.y = float32(*layout.X), float32(*layout.Y)
		} else {
			b.geometryFallbacks++
		}
		if layout.W != nil && layout.H != nil {
			box.w, box.h = float32(*layout.W), float32(*layout.H)
		} else {
			b.geometryFallbacks++
		}
		indexByID[info.ID] = index
		b.images = append(b.images, bitmap)
		b.geometry = append(b.geometry, box)
	}
	for _, relationship := range data.Relationships {
		from, fromOK := indexByID[relationship.SourceImageID]
		to, toOK := indexByID[relationship.DerivedImageID]
		if fromOK && toOK {
			b.edges = append(b.edges, edge{from, to})
		}
	}
	viewport, err := imageService.GetViewport(copyPath)
	if err != nil {
		return nil, adapterStage("viewport")
	}
	if viewport != nil {
		b.x, b.y, b.zoom = float32(viewport.X), float32(viewport.Y), float32(viewport.Zoom)
	}
	failed = false
	return b, nil
}

func loadLoomBitmap(thumbURL, previewURL string) (*ui.Bitmap, bool, error) {
	if decoded, err := requestLoomImage(thumbURL, service.ServeThumb); err == nil {
		return ui.NewBitmap(decoded), false, nil
	}
	if previewURL != "" {
		parsed, err := url.Parse(previewURL)
		if err == nil {
			query := parsed.Query()
			query.Set("w", "640")
			parsed.RawQuery = query.Encode()
			if decoded, previewErr := requestLoomImage(parsed.RequestURI(), service.ServePreview); previewErr == nil {
				return ui.NewBitmap(decoded), true, nil
			}
		}
	}
	return nil, false, errors.New("no Loom rendition decoded")
}

func requestLoomImage(requestURL string, handler http.HandlerFunc) (image.Image, error) {
	request := httptest.NewRequest(http.MethodGet, requestURL, nil)
	response := httptest.NewRecorder()
	handler(response, request)
	result := response.Result()
	defer result.Body.Close()
	if result.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Loom rendition returned status %d", result.StatusCode)
	}
	decoded, _, err := image.Decode(result.Body)
	if err != nil {
		return nil, fmt.Errorf("decode Loom rendition: %w", err)
	}
	return decoded, nil
}

func copyLoomRepository(sourcePath string) (string, func(), error) {
	source, err := filepath.Abs(sourcePath)
	if err != nil || !store.IsRepo(source) {
		return "", nil, adapterStage("source-check")
	}
	temp, err := os.MkdirTemp("/tmp/opencode", "mygo-private-repo-")
	if err != nil {
		return "", nil, adapterStage("temp-directory")
	}
	cleanup := func() { _ = os.RemoveAll(temp) }
	copyPath := filepath.Join(temp, "repo")
	if err := copyRepositoryTree(source, copyPath); err != nil {
		cleanup()
		if stage, ok := err.(adapterStage); ok {
			return "", nil, stage
		}
		return "", nil, adapterStage("copy-io")
	}
	return copyPath, cleanup, nil
}

func copyRepositoryTree(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if relative == ".git" || relative == ".jj" {
			return filepath.SkipDir
		}
		target := filepath.Join(destination, relative)
		readPath := path
		if entry.Type()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return nil
			}
			target, err := os.Stat(resolved)
			if err != nil || !target.Mode().IsRegular() {
				return nil
			}
			relativeTarget, err := filepath.Rel(source, resolved)
			if err != nil || relativeTarget == ".." || strings.HasPrefix(relativeTarget, ".."+string(filepath.Separator)) {
				return nil
			}
			readPath = resolved
		} else if !entry.IsDir() && !entry.Type().IsRegular() {
			return adapterStage("unsupported-file-type")
		}
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		input, err := os.Open(readPath)
		if err != nil {
			return adapterStage("copy-read")
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = input.Close()
			return adapterStage("copy-write")
		}
		_, copyErr := io.Copy(output, input)
		inputErr := input.Close()
		outputErr := output.Close()
		if errors.Join(copyErr, inputErr, outputErr) != nil {
			return adapterStage("copy-io")
		}
		return nil
	})
}

func remapCopiedImagePaths(sourcePath, copyPath string) error {
	source, err := filepath.Abs(sourcePath)
	if err != nil {
		return adapterStage("source-path")
	}
	repo, err := store.Bootstrap(copyPath)
	if err != nil {
		return adapterStage("copy-database-open")
	}
	images, listErr := repo.ListImages()
	if listErr != nil {
		_ = repo.Close()
		return adapterStage("copy-database-read")
	}
	unavailable := 0
	for _, img := range images {
		original := img.FilePath
		if !filepath.IsAbs(original) {
			original = filepath.Join(source, original)
		}
		original, err := filepath.Abs(original)
		if err != nil {
			unavailable++
			continue
		}
		relative, err := filepath.Rel(source, original)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			unavailable++
			continue
		}
		localPath := filepath.Join(copyPath, relative)
		info, err := os.Stat(localPath)
		if err != nil || !info.Mode().IsRegular() {
			unavailable++
			continue
		}
		if _, err := repo.DB.Exec(`UPDATE images SET file_path = ?, thumb_path = NULL WHERE id = ?`, localPath, img.ID); err != nil {
			_ = repo.Close()
			return adapterStage("copy-database-update")
		}
	}
	if err := repo.Close(); err != nil {
		return adapterStage("copy-database-close")
	}
	if unavailable != 0 {
		return adapterFailure{stage: "image-sources-not-in-copy", count: unavailable}
	}
	return nil
}
