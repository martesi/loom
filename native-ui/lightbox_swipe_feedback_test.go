package nativeui

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestLightboxSwipeShowsAndCancelsLiveOffset(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("cached preview fixture unavailable on this platform")
	}
	isolateConfigDir(t)
	repoPath, first, _, _ := seedLightboxFixture(t)
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	click(filepath.Base(repoPath))
	awaitDesktopWorkspace(t, d, dispatcher)
	tester.Frame()
	openFolderPreviewForID(t, d, dispatcher, tester, first.ID)
	box := d.lightbox
	waitLightboxBitmap(t, box, dispatcher, tester)
	stage, ok := tester.AccessByRole(ui.RoleRegion, "Preview image")
	if !ok {
		t.Fatal("preview stage missing")
	}
	x, y := stage.Bounds.X+stage.Bounds.W/2, stage.Bounds.Y+stage.Bounds.H/2
	row := func() []byte {
		screen := tester.Image()
		left := screen.PixOffset(int(stage.Bounds.X+2), int(y))
		right := screen.PixOffset(int(stage.Bounds.X+stage.Bounds.W-2), int(y))
		return bytes.Clone(screen.Pix[left:right])
	}
	baseline := row()
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x - 50, Y: y})
	tester.MoveTo(ui.Point{X: x - 200, Y: y})
	if bytes.Equal(row(), baseline) || box.position.id != first.ID {
		t.Fatal("the current image did not follow the drag before release")
	}
	tester.CancelPress()
	if !bytes.Equal(row(), baseline) || box.position.id != first.ID {
		t.Fatal("cancel did not restore the initial image position")
	}

	tester.Scroll(ui.Point{X: x, Y: y}, 40, 0)
	tester.Scroll(ui.Point{X: x, Y: y}, 100, 0)
	if bytes.Equal(row(), baseline) || box.position.id != first.ID {
		t.Fatal("the current image did not follow the incomplete trackpad swipe")
	}
	tester.Advance(2*lightboxSwipeDuration + 100*time.Millisecond)
	if !bytes.Equal(row(), baseline) || box.position.id != first.ID {
		t.Fatal("an incomplete trackpad swipe did not return to the initial position")
	}
}

func TestLightboxSwipeShowsTheIncomingSlide(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("cached preview fixture unavailable on this platform")
	}
	isolateConfigDir(t)
	repoPath, first := seedSwipeNeighborFixture(t)
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	if err := tester.Click(filepath.Base(repoPath)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, d, dispatcher)
	tester.Frame()
	openCatalogDrawer(t, tester)
	d.assetSortAction()(assetsNameAscending)
	tester.Frame()
	openFolderPreviewForID(t, d, dispatcher, tester, first)
	box := d.lightbox
	waitLightboxBitmap(t, box, dispatcher, tester)
	stage, ok := tester.AccessByRole(ui.RoleRegion, "Preview image")
	if !ok || len(box.position.deck) != 3 {
		t.Fatalf("expected preview of three slides, got %v", box.position.deck)
	}
	x, y := stage.Bounds.X+stage.Bounds.W/2, stage.Bounds.Y+stage.Bounds.H/2
	left, right := int(x)-450, int(x)+450
	pixel := func(at int) color.RGBA { return tester.Image().RGBAAt(at, int(y)) }
	leftStart, rightStart := pixel(left), pixel(right)
	drag := func(delta float32) {
		tester.Press(ui.Point{X: x, Y: y}, 0)
		tester.MoveTo(ui.Point{X: x + delta/5, Y: y})
		tester.MoveTo(ui.Point{X: x + delta, Y: y})
	}
	waitPixel := func(at int, expected color.RGBA) {
		t.Helper()
		timeout := time.After(3 * time.Second)
		for pixel(at) != expected {
			select {
			case dispatch := <-dispatcher.updates:
				dispatch()
				tester.Frame()
			case <-timeout:
				t.Fatalf("incoming slide pixel got %v, want %v", pixel(at), expected)
			}
		}
	}
	drag(-350)
	waitPixel(right, color.RGBA{G: 128, A: 255})
	if box.position.id != first {
		t.Fatal("the incoming next slide changed selection before release")
	}
	tester.CancelPress()
	if pixel(right) != rightStart {
		t.Fatal("cancel did not hide the incoming next slide")
	}

	tester.Advance(time.Second)
	drag(350)
	waitPixel(left, color.RGBA{B: 255, A: 255})
	if box.position.id != first {
		t.Fatal("the incoming wrapped previous slide changed selection before release")
	}
	tester.CancelPress()
	if pixel(left) != leftStart {
		t.Fatal("cancel did not hide the incoming previous slide")
	}

	tester.Advance(time.Second)
	tester.Key(ui.Cmd, ui.KeyEqual)
	drag(-350)
	if got := pixel(right); got != rightStart {
		t.Fatalf("zoomed pan must not draw the incoming slide: %v", got)
	}
	tester.CancelPress()

	// A queued frame from the first visit must not paint after a round trip
	// to the same image and repository.
	owner, _, _, _ := d.lightboxPreview.current()
	next, _ := box.asset(box.position.neighbor(1))
	tester.Key(ui.Cmd, ui.Key0)
	tester.Key(0, ui.KeyRight)
	tester.Key(0, ui.KeyLeft)
	if box.position.id != first {
		t.Fatal("keyboard navigation did not return to the first slide")
	}
	d.runOnUI(func() {
		d.lightboxPreview.applyLightboxNeighborOnUI(previewPrefetch{
			owner: owner, request: service.PreviewRequest{ImageID: next.ID}, source: previewSourceForSlide(next),
		}, service.PreviewResult{Image: image.NewRGBA(image.Rect(0, 0, 2, 2))})
	})
	if box.neighbors[0].bitmap != nil || box.neighbors[1].bitmap != nil {
		t.Fatal("a neighbor from the first visit survived navigation")
	}
}

func seedSwipeNeighborFixture(t *testing.T) (string, int64) {
	t.Helper()
	repoPath := t.TempDir()
	all := []struct {
		name string
		fill color.RGBA
		webp string
	}{
		{"01-red.png", color.RGBA{R: 255, A: 255}, ""},
		{"02-green.png", color.RGBA{G: 128, A: 255}, "UklGRhwAAABXRUJQVlA4TA8AAAAvH8ADAAdQwIj+ByKi/wEA"},
		{"03-blue.png", color.RGBA{B: 255, A: 255}, "UklGRhwAAABXRUJQVlA4TA8AAAAvH8ADAAcQ0f/+ByKi/wEA"},
	}
	cache := make(map[string]string, len(all))
	for _, asset := range all {
		bitmap := image.NewRGBA(image.Rect(0, 0, 1600, 800))
		draw.Draw(bitmap, bitmap.Bounds(), image.NewUniform(asset.fill), image.Point{}, draw.Src)
		file, err := os.Create(filepath.Join(repoPath, asset.name))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(png.Encode(file, bitmap), file.Close()); err != nil {
			t.Fatal(err)
		}
		cache[asset.name] = asset.webp
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != len(all) {
		t.Fatalf("register swipe fixture: %v, %v", images, err)
	}
	var first int64
	for _, asset := range images {
		name := filepath.Base(asset.FilePath)
		if name == all[0].name {
			first = asset.ID
		}
		if encoded := cache[name]; encoded != "" {
			webp, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				t.Fatal(err)
			}
			seedPreviewCacheBytes(t, repo.Path, asset, previewTier, webp)
		}
	}
	if first == 0 {
		t.Fatal("first slide missing from fixture")
	}
	return repo.Path, first
}
