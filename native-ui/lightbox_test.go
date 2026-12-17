package nativeui

import (
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestLightboxFolderDismissalRestoresOpeningRow(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, path)
	openCatalogDrawer(t, tester)
	label := assetListItemLabel(images["tie-a.png"].ID, "tie-a.png")
	for _, dismiss := range []string{"Escape", "Close preview"} {
		openFolderPreviewForID(t, desktop, dispatcher, tester, images["tie-a.png"].ID)
		waitLightboxBitmap(t, desktop.lightbox, dispatcher, tester)
		if dismiss == "Escape" {
			tester.Key(0, ui.KeyEscape)
		} else if err := tester.Click(dismiss); err != nil {
			t.Fatal(err)
		}
		tester.Advance(80 * time.Millisecond)
		tester.Frame()
		if desktop.lightbox != nil || !tester.Focused(label) {
			t.Fatalf("%s did not close Lightbox and restore focus to %q", dismiss, label)
		}
		tester.Key(0, ui.KeyTab)
		tester.Frame()
		focusInFolder := slices.ContainsFunc(tester.AccessAll(), func(node ui.AccessInfo) bool {
			return node.Focused && node.Role == ui.RoleButton &&
				node.Name != label && strings.HasPrefix(node.Name, "Asset list item ")
		})
		if !focusInFolder {
			t.Fatalf("Tab after %s did not advance to another folder row", dismiss)
		}
	}
}

func TestLightboxAssetsFixtureOpensCyclesZoomsAndCloses(t *testing.T) {
	isolateConfigDir(t)
	repoPath, first, second, outside := seedLightboxFixture(t)
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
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
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	click(assetListItemLabel(first.ID, filepath.Base(first.FilePath)))
	var staleSelect func(int64)
	desktop.runOnUI(func() { staleSelect = desktop.selectAssetActionOnUI() })
	openSelectedFolderPreview(t, desktop, dispatcher, tester)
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
	if desktop.palette.Open || !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{first.ID}) {
		t.Fatal("Lightbox permitted an underlying selection or global palette shortcut")
	}

	if cachedPreviewFixtureSupported() {
		waitLightboxBitmap(t, s, dispatcher, tester)
		click("Zoom in")
		if s.camera.zoom <= 1 {
			t.Fatal("lightbox zoom control did not change the image scale")
		}
		stage, found := tester.AccessByRole(ui.RoleRegion, "Preview image")
		if !found {
			t.Fatal("preview stage missing")
		}
		x, y := stage.Bounds.X+stage.Bounds.W/2, stage.Bounds.Y+stage.Bounds.H/2
		tester.Press(ui.Point{X: x, Y: y}, 0)
		tester.MoveTo(ui.Point{X: x + 20, Y: y + 13})
		tester.Release(ui.Point{X: x + 20, Y: y + 13})
		if s.camera.offsetX == 0 && s.camera.offsetY == 0 {
			t.Fatal("drag did not pan the zoomed preview")
		}
		tester.Key(0, ui.KeyRight)
		tester.Frame()
		if s.position.id != first.ID {
			t.Fatal("Right arrow changed slide while zoomed instead of panning")
		}
		click("Zoom out")
		swipe := func(dx, dy float32, cancel bool) {
			t.Helper()
			tester.Advance(time.Second)
			tester.Press(ui.Point{X: x, Y: y}, 0)
			tester.MoveTo(ui.Point{X: x + dx/4, Y: y + dy/4})
			tester.MoveTo(ui.Point{X: x + dx, Y: y + dy})
			if cancel {
				tester.CancelPress()
			} else {
				tester.Release(ui.Point{X: x + dx, Y: y + dy})
			}
		}
		swipe(-16, 0, false)
		swipe(-40, 140, false)
		swipe(-200, 0, true)
		if s.position.id != first.ID {
			t.Fatal("short, vertical, or canceled drag changed the carousel")
		}
		swipe(-200, 0, false)
		if s.position.id != second.ID {
			t.Fatal("unzoomed drag did not advance the carousel")
		}
		waitLightboxBitmap(t, s, dispatcher, tester)
		swipe(200, 0, false)
		if s.position.id != first.ID {
			t.Fatal("reverse drag did not return to the previous image")
		}
		waitLightboxBitmap(t, s, dispatcher, tester)
		tester.Scroll(ui.Point{X: x, Y: y}, 40, 0)
		tester.Scroll(ui.Point{X: x, Y: y}, stage.Bounds.W*0.12, 0)
		click("Zoom in")
		click("Zoom out")
		tester.Scroll(ui.Point{X: x, Y: y}, stage.Bounds.W*0.10, 0)
		if s.position.id != first.ID {
			t.Fatal("unfinished trackpad gesture survived manual zoom and changed the slide")
		}
		tester.Advance(2 * time.Second)
		tester.Scroll(ui.Point{X: x, Y: y}, 40, 0)
		tester.Scroll(ui.Point{X: x, Y: y}, stage.Bounds.W*0.12, 0)
		tester.Key(0, ui.KeyRight)
		tester.Frame()
		waitLightboxBitmap(t, s, dispatcher, tester)
		tester.Scroll(ui.Point{X: x, Y: y}, stage.Bounds.W*0.10, 0)
		if s.position.id != second.ID {
			t.Fatal("unfinished trackpad gesture crossed the keyboard slide transition")
		}
		click("Previous image")
		waitLightboxBitmap(t, s, dispatcher, tester)
		tester.Advance(2 * time.Second)
		tester.Scroll(ui.Point{X: x, Y: y}, 40, 0)
		if s.position.id != first.ID {
			t.Fatal("trackpad navigated before reaching the swipe threshold")
		}
		tester.Scroll(ui.Point{X: x, Y: y}, stage.Bounds.W/3, 0)
		if s.position.id != second.ID {
			t.Fatal("horizontal trackpad swipe did not advance the carousel")
		}
		waitLightboxBitmap(t, s, dispatcher, tester)
		tester.Scroll(ui.Point{X: x, Y: y}, stage.Bounds.W/3, 0)
		tester.Scroll(ui.Point{X: x, Y: y}, stage.Bounds.W/3, 0)
		if s.position.id != second.ID {
			t.Fatal("the tail of one trackpad swipe advanced more than one slide")
		}
		click("Previous image")
	}
	seedPreviewCache(t, repoPath, outside, canvasPosterTier)
	click("Show info panel")
	if _, found := tester.AccessByRole(ui.RoleRegion, "Image info"); !found ||
		!tester.HasText("Canvas") {
		t.Fatalf("info panel or connected Canvas placement missing: %q", tester.Texts())
	}
	showRelatedForTest(t, tester)
	related := canvasPosterKey{id: outside.ID}
	desktop.lightboxPreview.mu.Lock()
	demand := slices.Clone(desktop.lightboxPreview.canvasPosters.keys)
	desktop.lightboxPreview.mu.Unlock()
	if !slices.Equal(demand, []canvasPosterKey{related}) {
		t.Fatalf("related preview demand = %v, want only %v", demand, related)
	}
	if cachedPreviewFixtureSupported() {
		awaitLightboxRelatedPoster(t, desktop, dispatcher, tester, related)
		node, found := tester.AccessByRole(ui.RoleButton, "outside.png")
		if !found || !canvasPosterHasFixturePixels(tester.Image(), node.Bounds) {
			t.Fatal("related button did not paint its thumbnail")
		}
	}
	// Left/Right on a tab selects the adjacent tab, not another photo.
	if err := tester.Focus("Hide info panel"); err != nil {
		t.Fatal(err)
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
	click("Back")
	if s.position.id != first.ID || slices.Contains(s.position.deck, second.ID) {
		t.Fatal("Back did not return to the source image in the connected Canvas deck")
	}
	click("Forward")
	if s.position.id != outside.ID {
		t.Fatal("forward history did not restore the related image")
	}
	click("Back")
	click("Next image")
	if s.position.id != outside.ID {
		t.Fatalf("Next after Back did not stay in the connected Canvas deck: %v", s.position.deck)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.lightbox != nil || !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{first.ID}) || len(s.relatedPosterBitmaps) != 0 {
		t.Fatal("Escape did not close the lightbox, release related poster demand, and retain selection")
	}
}

func awaitLightboxRelatedPoster(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, key canvasPosterKey) {
	t.Helper()
	s := desktop.lightbox
	awaitRepositoryPhase(t, dispatcher, func() bool {
		return s.relatedPosterBitmaps[key] == nil
	}, tester.Frame, "Lightbox related poster")
}

func seedLightboxFixture(t *testing.T) (string, store.Image, store.Image, store.Image) {
	t.Helper()
	return lightboxFixture(t, true)
}

func lightboxFixture(t *testing.T, cache bool) (string, store.Image, store.Image, store.Image) {
	t.Helper()
	repoPath := t.TempDir()
	name := "first.png"
	file, err := os.Create(filepath.Join(repoPath, name))
	if err != nil {
		t.Fatal(err)
	}
	bitmap := image.NewRGBA(image.Rect(0, 0, 1600, 800))
	draw.Draw(bitmap, image.Rect(0, 0, 800, 800), image.NewUniform(color.RGBA{R: 240, A: 255}), image.Point{}, draw.Src)
	draw.Draw(bitmap, image.Rect(800, 0, 1600, 800), image.NewUniform(color.RGBA{G: 240, A: 255}), image.Point{}, draw.Src)
	if err := errors.Join(png.Encode(file, bitmap), file.Close()); err != nil {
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
	repoPath = repo.Path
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
	if cache {
		seedPreviewCache(t, repoPath, first, previewTier)
		seedPreviewCache(t, repoPath, second, previewTier)
	}
	return repoPath, first, second, outside
}

func seedLightboxRelatedPoster(t *testing.T, path string, related store.Image) {
	t.Helper()
	// Lossless WebP for the 32×24 blue outside.png source in lightboxFixture.
	// These control and Busy tests exercise existing renditions without FFmpeg.
	const blue = "UklGRhwAAABXRUJQVlA4TA8AAAAvH8AFAAcQUeT+ByKi/wEA"
	webp, err := base64.StdEncoding.DecodeString(blue)
	if err != nil {
		t.Fatal(err)
	}
	seedPreviewCacheBytes(t, path, related, canvasPosterTier, webp)
}

func TestLightboxCanvasOpensAndTraversesLinkedImages(t *testing.T) {
	isolateConfigDir(t)
	repoPath, first, second, outside := seedLightboxFixture(t)
	if err := (&service.SettingsService{}).Set(repoPath, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	updates := make([]service.GeometryUpdate, 0, 3)
	for i, asset := range []store.Image{first, second, outside} {
		x, y, width, height := 40+float64(i)*205, 50.0, 160.0, 100.0
		updates = append(updates, service.GeometryUpdate{ImageID: asset.ID, X: &x, Y: &y, W: &width, H: &height})
	}
	if err := (&service.ImageService{}).SetGeometry(repoPath, updates); err != nil {
		t.Fatal(err)
	}
	const width, height = 1200, 800
	desktop, dispatcher, tester := openNativeArrangeJourney(t, repoPath, width, height)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	button := func(label string) ui.AccessInfo {
		t.Helper()
		b, ok := tester.AccessByRole(ui.RoleButton, label)
		if !ok {
			b, ok = tester.AccessByRole(ui.RoleToggleButton, label)
		}
		if !ok {
			t.Fatalf("missing button %q: %q", label, tester.Texts())
		}
		return b
	}
	hasInfo := func(want bool) {
		t.Helper()
		if _, got := tester.AccessByRole(ui.RoleRegion, "Image info"); got != want {
			t.Fatalf("image information visible = %t, want %t", got, want)
		}
	}
	assertImage := func(asset store.Image) {
		t.Helper()
		stage, found := tester.AccessByRole(ui.RoleRegion, "Preview image")
		if desktop.lightbox == nil || desktop.lightbox.position.id != asset.ID ||
			!found || stage.Description != filepath.Base(asset.FilePath) {
			t.Fatalf("preview did not show %q: %q", asset.FilePath, tester.Texts())
		}
	}
	for _, asset := range []store.Image{first, second, outside} {
		button(canvasAssetLabel(asset.ID, filepath.Base(asset.FilePath)))
	}
	label := canvasAssetLabel(outside.ID, filepath.Base(outside.FilePath))
	click(label)
	if _, found := tester.AccessByRole(ui.RoleDialog, "Image preview"); found || desktop.selectedID != outside.ID {
		t.Fatal("single Canvas click did not select without preview")
	}
	bounds := button(label).Bounds
	tester.ClickCount(bounds.Center(), 2)
	tester.Frame()
	assertImage(outside)
	dialog, found := tester.AccessByRole(ui.RoleDialog, "Image preview")
	if !found {
		t.Fatal("double-click did not open the accessible preview dialog")
	}
	close := button("Close preview").Bounds
	info := button("Show info panel").Bounds
	if middle := float32(width / 2); close.X+close.W >= middle || info.X <= middle || close.Y+5 != info.Y {
		t.Fatalf("top controls do not span the window: dialog=%+v close=%+v info=%+v", dialog.Bounds, close, info)
	}
	hasInfo(false)
	click("Show info panel")
	hasInfo(true)
	showRelatedForTest(t, tester)
	if !slices.Contains(tester.Texts(), "Derived from · 1") || !button("Back").Disabled || !button("Forward").Disabled {
		t.Fatal("initial image info/history state is incorrect")
	}
	click(filepath.Base(first.FilePath))
	assertImage(first)
	if button("Back").Disabled || !button("Forward").Disabled {
		t.Fatal("related jump did not enable only Back")
	}
	click("Back")
	assertImage(outside)
	if !button("Back").Disabled || button("Forward").Disabled {
		t.Fatal("Back did not enable only Forward")
	}
	click("Forward")
	assertImage(first)
	for _, step := range []struct {
		button string
		asset  store.Image
	}{
		{"Previous image", outside},
		{"Next image", first},
		{"Next image", outside},
		{"Previous image", first},
	} {
		click(step.button)
		assertImage(step.asset)
	}
	if len(desktop.lightbox.position.deck) != 2 {
		t.Fatal("unrelated Canvas image entered the two-item carousel")
	}
	tester.Key(0, ui.KeyI)
	tester.Frame()
	hasInfo(false)
	tester.Key(0, ui.KeyI)
	tester.Frame()
	hasInfo(true)

	if cachedPreviewFixtureSupported() {
		waitLightboxBitmap(t, desktop.lightbox, dispatcher, tester)
		stage, ok := tester.AccessByRole(ui.RoleRegion, "Preview image")
		if !ok {
			t.Fatal("preview stage missing")
		}
		before := previewFixtureColorPixels(tester.Image(), stage.Bounds)
		tester.Wheel(ui.Point{X: stage.Bounds.X + stage.Bounds.W/2, Y: stage.Bounds.Y + stage.Bounds.H/2}, 0, -600, false, 0)
		tester.Frame()
		after := previewFixtureColorPixels(tester.Image(), stage.Bounds)
		if before == 0 || after <= before || desktop.lightbox.camera.zoom != 2 {
			t.Fatalf("wheel did not enlarge the painted fixture: fixture pixels %d → %d; %q", before, after, tester.Texts())
		}
	} else {
		const fallback = "Preview unavailable"
		deadline := time.After(4 * time.Second)
		for !slices.Contains(tester.Texts(), fallback) {
			select {
			case update := <-dispatcher.updates:
				update()
				tester.Frame()
			case <-deadline:
				t.Fatalf("missing unsupported preview status: %q", tester.Texts())
			}
		}
		if !button("Zoom in").Disabled || !button("Zoom out").Disabled {
			t.Fatal("zoom is available without preview pixels")
		}
	}
	click("Close preview")
	if _, found := tester.AccessByRole(ui.RoleDialog, "Image preview"); found || desktop.selectedID != outside.ID {
		t.Fatal("Close did not restore the Canvas selection")
	}
	for _, asset := range []store.Image{first, second, outside} {
		button(canvasAssetLabel(asset.ID, filepath.Base(asset.FilePath)))
	}
	if !tester.Focused(label) {
		t.Fatal("Close did not return focus to the Canvas card that opened Lightbox")
	}
	tester.Advance(time.Second)
	firstLabel := canvasAssetLabel(first.ID, filepath.Base(first.FilePath))
	// A native double click has a first press on the same target.
	click(firstLabel)
	if desktop.lightbox != nil || desktop.selectedID != first.ID {
		t.Fatal("first press did not select the next Canvas card without opening preview")
	}
	card := button(firstLabel).Bounds
	tester.ClickCount(card.Center(), 2)
	assertImage(first)
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.lightbox != nil || !tester.Focused(firstLabel) {
		t.Fatal("Escape did not close Lightbox and return focus to the opening Canvas card")
	}
}

func previewFixtureColorPixels(frame *image.RGBA, stage ui.Rect) int {
	bounds := image.Rect(int(stage.X), int(stage.Y), int(stage.X+stage.W), int(stage.Y+stage.H)).Intersect(frame.Bounds())
	count := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			pixel := frame.RGBAAt(x, y)
			if pixel.B < 45 && ((pixel.R > 180 && pixel.G < 45) || (pixel.G > 180 && pixel.R < 45)) {
				count++
			}
		}
	}
	return count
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

func showRelatedForTest(t *testing.T, tester *ui.Tester) {
	t.Helper()
	for _, button := range tester.AccessAll() {
		if button.Role == ui.RoleTab && strings.HasPrefix(button.Name, "Related · ") {
			tester.ClickAt(button.Bounds.Center())
			tester.Frame()
			return
		}
	}
	t.Fatal("Related tab missing")
}

func TestLightboxFolderReplacementDoesNotFocusSameRowInNewRepository(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	replacement, others := seedAssetSortAssets(t)
	if images["tie-a.png"].ID != others["tie-a.png"].ID {
		t.Fatal("fixture needs the same row identity in both repositories")
	}
	d, dispatch, tester := openArchivedAssetBrowser(t, path)
	openCatalogDrawer(t, tester)
	id := images["tie-a.png"].ID
	openFolderPreviewForID(t, d, dispatch, tester, id)

	d.openRepository(replacement)
	awaitDesktopLoad(t, d, dispatch)
	tester.Frame()
	assertRepositoryPathSameFile(t, replacement, d.workspace.Repository.Path)
	openCatalogDrawer(t, tester)
	tester.Advance(150 * time.Millisecond)
	label := assetListItemLabel(id, "tie-a.png")
	if _, shown := tester.AccessByRole(ui.RoleButton, label); !shown || d.lightbox != nil || tester.Focused(label) {
		t.Fatalf("replacement inherited the old Lightbox row focus: %q", tester.Texts())
	}
}
