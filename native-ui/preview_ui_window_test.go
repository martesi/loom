package nativeui

import (
	"image/color"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestDesktopPreviewClosedWindowFencesGatedPixelsAcrossRepositoryReopen(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("native media preview requires Linux or Windows")
	}
	isolateConfigDir(t)
	red := color.RGBA{R: 225, A: 255}
	green := color.RGBA{G: 225, A: 255}
	blue := color.RGBA{B: 225, A: 255}
	oldPath, oldID := seedPreviewWindowMedia(t, "first.png", red)
	otherPath, otherID := seedPreviewWindowMedia(t, "other.png", green)
	if oldID != otherID {
		t.Fatal("independent repositories must reuse the same numeric asset ID")
	}
	old, oldQueue, oldView := openPreviewWindowMedia(t, oldPath)
	other, otherQueue, otherView := openPreviewWindowMedia(t, otherPath)
	yielded, returned := make(chan bool, 1), make(chan struct{})
	release := sync.OnceFunc(func() { close(returned) })
	defer release()
	old.lightboxPreview = newDesktopPreviewWithPresentation(old, old.applyLightboxPreviewOnUI, false)
	old.lightboxPreview.afterLookup = func(identity previewIdentity, current bool) {
		if identity.imageID == oldID {
			yielded <- current
			<-returned
		}
	}

	openFolderPreviewForID(t, old, oldQueue, oldView, oldID)
	select {
	case current := <-yielded:
		if !current || old.lightbox.bitmap != nil {
			t.Fatal("the old window did not hold a current real result before painting")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the old window's original pixels did not reach publication")
	}
	openFolderPreviewForID(t, other, otherQueue, otherView, otherID)
	assertWindowPreviewColor(t, other, otherQueue, otherView, green)

	oldWindow, otherWindow := &mygo.Window{}, &mygo.Window{}
	host := desktopWindows{
		open: map[*mygo.Window]desktopWindow{
			oldWindow: {desktop: old, path: oldPath}, otherWindow: {desktop: other, path: otherPath},
		},
		closing: make(map[*mygo.Window]desktopWindow),
	}
	closingSlide := old.lightbox
	host.remove(oldWindow)
	if !host.repositoryClosing(oldPath) || host.findRepository(oldPath, nil) != nil ||
		host.findRepository(otherPath, nil) != otherWindow {
		t.Fatal("closing the original window lost its reservation or interrupted another repository")
	}
	release()
	host.draining.Wait()
	if host.err != nil || host.repositoryClosing(oldPath) || old.lightbox != nil || closingSlide.bitmap != nil {
		t.Fatalf("closed window retained or published its held preview: %v", host.err)
	}
	assertWindowPreviewColor(t, other, otherQueue, otherView, green)

	// Replace the source within the same repository and preserve its catalog ID.
	writePNG(t, filepath.Join(oldPath, "first.png"), blue)
	if _, err := (&service.ImageService{}).RescanRepositoryContext(t.Context(), oldPath); err != nil {
		t.Fatal(err)
	}
	fresh, freshQueue, freshView := openPreviewWindowMedia(t, oldPath)
	openFolderPreviewForID(t, fresh, freshQueue, freshView, oldID)
	assertWindowPreviewColor(t, fresh, freshQueue, freshView, blue)
	assertWindowPreviewColor(t, other, otherQueue, otherView, green)
}

func seedPreviewWindowMedia(t *testing.T, name string, pixel color.RGBA) (string, int64) {
	t.Helper()
	path := t.TempDir()
	writePNG(t, filepath.Join(path, name), pixel)
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	if _, err = repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	assets, err := repo.ListImages()
	if err != nil || len(assets) != 1 {
		t.Fatalf("register one real image: %v / %v", assets, err)
	}
	return repo.Path, assets[0].ID
}

func openPreviewWindowMedia(t *testing.T, path string) (*Desktop, *queuedDispatcher, *ui.Tester) {
	t.Helper()
	d := NewDesktop(nil)
	queue := attachPaletteTestDispatcher(t, d)
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	d.openRepository(path)
	awaitDesktopLoad(t, d, queue)
	tester.Frame()
	return d, queue, tester
}

func assertWindowPreviewColor(t *testing.T, d *Desktop, q *queuedDispatcher, v *ui.Tester, want color.RGBA) {
	t.Helper()
	if d.lightbox == nil {
		t.Fatal("window lost its Lightbox")
	}
	waitLightboxBitmap(t, d.lightbox, q, v)
	v.Frame()
	stage, ok := v.AccessByRole(ui.RoleRegion, "Preview image")
	if !ok {
		t.Fatal("window lost its preview stage")
	}
	got := v.Image().RGBAAt(int(stage.Bounds.X+stage.Bounds.W/2), int(stage.Bounds.Y+stage.Bounds.H/2))
	if got != want {
		t.Fatalf("window preview painted %v; want %v", got, want)
	}
}

func TestDesktopPreviewViewToEditRejectsOldCanvasViewerPixels(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("native media preview requires Linux or Windows")
	}
	isolateConfigDir(t)
	const name = "canvas.png"
	pixel := color.RGBA{R: 150, G: 120, B: 80, A: 255}
	path, id := seedPreviewWindowMedia(t, name, pixel)
	writePNG(t, filepath.Join(path, "derived.png"), color.RGBA{B: 200, A: 255})
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		repo.Close()
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 2 {
		repo.Close()
		t.Fatalf("register View cluster: %v / %v", rows, err)
	}
	var related int64
	for _, row := range rows {
		if row.ID != id {
			related = row.ID
		}
	}
	if _, err := repo.LinkSource(id, related); err != nil {
		repo.Close()
		t.Fatal(err)
	}
	for i, node := range []int64{id, related} {
		if err := repo.SetCanvasPosition(node, 180+float64(i)*200, 120); err != nil {
			repo.Close()
			t.Fatal(err)
		}
		if err := repo.SetCanvasSize(node, 160, 120); err != nil {
			repo.Close()
			t.Fatal(err)
		}
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	settings := &service.SettingsService{}
	if err := settings.Set(path, canvasModeSetting, "view"); err != nil {
		t.Fatal(err)
	}
	d, queue, tester := openPreviewWindowMedia(t, path)
	if d.workspace.Mode != "view" {
		t.Fatalf("fixture must open in View mode: %s", d.workspace.Mode)
	}
	reached, resume := make(chan previewIdentity, 1), make(chan struct{})
	resumeOld := sync.OnceFunc(func() { close(resume) })
	defer resumeOld()
	var first sync.Once
	d.lightboxPreview = newDesktopPreviewWithPresentation(d, d.applyLightboxPreviewOnUI, false)
	d.lightboxPreview.afterLookup = func(identity previewIdentity, current bool) {
		if current {
			first.Do(func() {
				reached <- identity
				<-resume
			})
		}
	}
	open := func() {
		t.Helper()
		clickCanvasAsset(t, tester, d, id, name)
		tester.Frame()
		if err := tester.Click("Preview"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		if d.lightbox == nil || d.lightbox.position.id != id {
			t.Fatal("selected Canvas dock did not open the actual preview")
		}
	}
	open()
	oldViewer := d.lightbox
	var oldIdentity previewIdentity
	select {
	case oldIdentity = <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("View pixels did not reach the preview publication gate")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.lightbox != nil {
		t.Fatal("Escape did not dismiss View Lightbox")
	}
	if err := tester.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	awaitRepositoryPhase(t, queue, func() bool { return d.modeCommandID != 0 }, tester.Frame, "Canvas Edit")
	tester.Frame()
	if d.workspace.Mode != "edit" {
		t.Fatalf("mode did not commit to Edit: %s", d.workspace.Mode)
	}
	open()
	newViewer := d.lightbox
	newIdentity, _, requested, _ := d.lightboxPreview.current()
	if oldViewer == newViewer || newViewer.bitmap != nil || !requested ||
		oldIdentity.imageID != newIdentity.imageID || oldIdentity.requestID == newIdentity.requestID {
		t.Fatalf("same-image Edit reopened the earlier View request: old=%+v new=%+v", oldIdentity, newIdentity)
	}
	resumeOld()
	assertWindowPreviewColor(t, d, queue, tester, pixel)
	if d.lightbox != newViewer || oldViewer.bitmap != nil || d.workspace.Mode != "edit" || d.selectedID != id {
		t.Fatal("the late View result changed the Edit viewer, mode or Canvas selection")
	}
}
