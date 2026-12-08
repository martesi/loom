package nativeui

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestLightboxAssetsFixtureOpensCyclesZoomsAndCloses(t *testing.T) {
	isolateConfigDir(t)
	repoPath := t.TempDir()
	name := "first.png"
	file, err := os.Create(filepath.Join(repoPath, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, image.NewRGBA(image.Rect(0, 0, 1600, 800))), file.Close()); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(repoPath, "other")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(repoPath, "second.png"), color.RGBA{G: 200, A: 255})
	writePNG(t, filepath.Join(folder, "outside.png"), color.RGBA{B: 200, A: 255})
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 3 {
		t.Fatalf("three registered fixture images required: %v %v", images, err)
	}
	var first, second, outside store.Image
	for _, asset := range images {
		switch filepath.Base(asset.FilePath) {
		case name:
			first = asset
		case "second.png":
			second = asset
		case "outside.png":
			outside = asset
		}
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	if first.ID == 0 || second.ID == 0 || outside.ID == 0 {
		t.Fatal("missing fixture assets")
	}
	if err := (&service.ImageService{}).LinkSource(repoPath, first.ID, outside.ID); err != nil {
		t.Fatal(err)
	}
	seedPreviewCache(t, repoPath, first, previewTier)
	seedPreviewCache(t, repoPath, second, previewTier)
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	click(filepath.Base(repoPath))
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	clickAssetListItem(t, tester, desktop, first.ID, filepath.Base(first.FilePath))
	var staleSelect func(int64)
	desktop.runOnUI(func() { staleSelect = desktop.selectAssetActionOnUI() })
	click("Open image preview")
	s := desktop.lightbox
	if s == nil || s.position.id != first.ID || len(s.position.deck) != 2 || s.info {
		t.Fatalf("expected first fixture with a two-item folder deck and closed info panel, got %+v", s)
	}
	if _, found := tester.AccessByRole(ui.RoleDialog, "Image preview"); !found {
		t.Fatal("lightbox dialog is not exposed to accessibility")
	}
	desktop.runOnUI(func() { staleSelect(second.ID) })
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if desktop.palette.Open || desktop.selectedID != first.ID {
		t.Fatal("Lightbox permitted an underlying selection or global palette shortcut")
	}

	if runtime.GOOS == "linux" {
		waitLightboxBitmap(t, s, dispatcher, tester)
		click("Zoom in image")
		if s.camera.zoom <= 1 {
			t.Fatal("lightbox zoom control did not change the image scale")
		}
		stage, found := tester.AccessByRole(ui.RoleRegion, "Preview image")
		if !found {
			t.Fatal("preview stage missing")
		}
		x, y := stage.Bounds.X+stage.Bounds.W/2, stage.Bounds.Y+stage.Bounds.H/2
		tester.Press(x, y)
		tester.Move(x+20, y+13)
		tester.Release(x+20, y+13)
		if s.camera.offsetX == 0 && s.camera.offsetY == 0 {
			t.Fatal("drag did not pan the zoomed preview")
		}
		tester.Key(0, ui.KeyRight)
		tester.Frame()
		if s.position.id != first.ID {
			t.Fatal("Right arrow changed slide while zoomed instead of panning")
		}
		click("Zoom out image")
	}
	click("Image info")
	if _, found := tester.AccessByRole(ui.RoleRegion, "Image information"); !found {
		t.Fatal("info region did not open")
	}
	tester.Key(0, ui.KeyRight)
	tester.Frame()
	if s.position.id != second.ID || s.camera.zoom != 1 {
		t.Fatalf("Right did not move to the next image and reset zoom: %+v", s.position)
	}
	click("Next image")
	if s.position.id != first.ID {
		t.Fatal("folder carousel did not wrap to the first preview")
	}
	click("outside.png")
	if s.position.id != outside.ID || !slices.Contains(s.position.deck, outside.ID) {
		t.Fatal("related jump did not open the image outside the folder deck")
	}
	click("Preview back")
	if s.position.id != first.ID || !slices.Contains(s.position.deck, second.ID) {
		t.Fatal("history did not restore the original folder and image")
	}
	click("Preview forward")
	if s.position.id != outside.ID {
		t.Fatal("forward history did not restore the related image")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.lightbox != nil || desktop.selectedID != first.ID {
		t.Fatal("Escape did not close the lightbox with the underlying selection intact")
	}
}

func waitLightboxBitmap(t *testing.T, s *lightboxState, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	deadline := time.After(4 * time.Second)
	for s.bitmap == nil {
		select {
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case <-deadline:
			t.Fatalf("cached bitmap did not appear: %s", s.status)
		}
	}
}

func TestLightboxCanvasDeckExcludesDisconnectedAndTrashedAssets(t *testing.T) {
	canvas := &service.CanvasData{
		Images: []service.ImageInfo{{ID: 9}, {ID: 2}, {ID: 3, Trashed: true}, {ID: 1}},
		Relationships: []service.RelationshipInfo{
			{SourceImageID: 1, DerivedImageID: 2}, {SourceImageID: 1, DerivedImageID: 3},
		},
	}
	w := &WorkspaceData{Canvas: canvas, relations: buildRelationshipIndex(canvas, nil)}
	if got := canvasLightboxDeck(w, 2); !slices.Equal(got, []int64{2, 1}) {
		t.Fatalf("connected deck = %v", got)
	}
}

func TestLightboxZoomAnchorsAndClampsLikeWails(t *testing.T) {
	stage := ui.Rect{W: 100, H: 100}
	camera := lightboxCamera{zoom: 1, sourceW: 200, sourceH: 100}
	camera.imageBounds(stage)
	camera.changeZoom(2, 20, 0)
	if camera.offsetX != -10 || camera.maxZoom() != 4 {
		t.Fatalf("cursor anchor or natural pixel limit changed: %+v max=%g", camera, camera.maxZoom())
	}
	camera.pan(300, -80)
	if got, want := camera.imageBounds(stage), (ui.Rect{X: 0, Y: 0, W: 200, H: 100}); got != want {
		t.Fatalf("bounded rect = %+v, want %+v", got, want)
	}
	camera.changeZoom(1, 0, 0)
	if camera.offsetX != 0 || camera.offsetY != 0 {
		t.Fatal("leaving zoom did not reset the fit offsets")
	}
}
