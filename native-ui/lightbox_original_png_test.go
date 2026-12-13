//go:build linux || windows

package nativeui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestLightboxShowsProvenPickerPNGAtNaturalSize(t *testing.T) {
	isolateConfigDir(t)
	repoPath, first, _, _ := seedLightboxFixture(t)
	const name = "original-picked.png"
	const width, height = 1440, 720
	source := filepath.Join(t.TempDir(), name)
	f, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for _, half := range []struct {
		x int
		c color.RGBA
	}{{0, color.RGBA{B: 245, A: 255}}, {width / 2, color.RGBA{R: 245, B: 245, A: 255}}} {
		draw.Draw(img, image.Rect(half.x, 0, half.x+width/2, height), &image.Uniform{C: half.c}, image.Point{}, draw.Src)
	}
	if err := errors.Join(png.Encode(f, img), f.Close()); err != nil {
		t.Fatal(err)
	}
	ids, err := service.ImportPickedMedia(repoPath, []string{source})
	if err != nil || len(ids) != 1 {
		t.Fatalf("import Picker Copy: %v / %v", ids, err)
	}
	pickedID := ids[0]
	cache := filepath.Join(repoPath, ".loom", "thumbs")
	before, err := os.ReadDir(cache)
	if err != nil {
		t.Fatal(err)
	}

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	// Canvas and the Folders drawer may fill the same disk cache on a miss.
	// Keep their reads active without letting them write during this Lightbox test.
	desktop.preview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		return session.Lookup(ctx, request)
	}
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	desktop.openRepository(repoPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	// Preserve the Folders selection without changing the underlying Canvas.
	canvasSelection := desktop.selectedID
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	openFolderPreviewForID(t, desktop, dispatcher, tester, first.ID)
	s := desktop.lightbox
	if s == nil || s.position.id != first.ID || !slices.Contains(s.position.deck, pickedID) {
		t.Fatalf("wrong folder Lightbox: %+v", s)
	}
	waitLightboxBitmap(t, s, dispatcher, tester)
	if w, h := s.bitmap.Size(); w != 1600 || h != 800 {
		t.Fatalf("ordinary still did not retain its original dimensions: %d×%d", w, h)
	}

	for range len(s.position.deck) {
		if s.position.id == pickedID {
			break
		}
		click("Next image")
	}
	if s.position.id != pickedID {
		t.Fatal("the Picker Copy did not become the active slide")
	}
	waitLightboxBitmap(t, s, dispatcher, tester)
	if w, h := s.bitmap.Size(); w != width || h != height {
		t.Fatalf("original bitmap size = %d×%d, want %d×%d", w, h, width, height)
	}
	stage, ok := tester.AccessByRole(ui.RoleRegion, "Preview image")
	if !ok {
		t.Fatal("missing preview stage")
	}
	frame := tester.Image()
	y := int(stage.Bounds.Y + stage.Bounds.H/2)
	left := frame.RGBAAt(int(stage.Bounds.X+stage.Bounds.W/4), y)
	right := frame.RGBAAt(int(stage.Bounds.X+3*stage.Bounds.W/4), y)
	if left.R > 15 || left.B < 220 || right.R < 220 || right.B < 220 {
		t.Fatalf("original colors did not paint: left=%+v right=%+v", left, right)
	}

	click("Next image")
	waitLightboxBitmap(t, s, dispatcher, tester)
	ready, release := make(chan bool, 1), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	desktop.lightboxPreview.afterLookup = func(identity previewIdentity, current bool) {
		if identity.imageID == pickedID {
			ready <- current
			<-release
		}
	}
	click("Previous image")
	select {
	case current := <-ready:
		if !current {
			t.Fatal("original did not reach the current publication boundary")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("original lookup did not reach publication")
	}
	click("Close preview")
	unblock()
	select {
	case update := <-dispatcher.updates:
		update()
		tester.Frame()
	case <-time.After(5 * time.Second):
		t.Fatal("delayed original did not reach the UI dispatcher")
	}
	if desktop.lightbox != nil || s.bitmap != nil || desktop.selectedID != canvasSelection ||
		!slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{first.ID}) {
		t.Fatal("a delayed original painted after dismissing its Lightbox")
	}
	after, err := os.ReadDir(cache)
	if err != nil || !slices.EqualFunc(before, after, func(a, b os.DirEntry) bool { return a.Name() == b.Name() }) {
		t.Fatalf("Lightbox changed the preview cache: %v → %v / %v", before, after, err)
	}
	published, err := os.ReadFile(filepath.Join(repoPath, name))
	input, inputErr := os.ReadFile(source)
	if err != nil || inputErr != nil || !bytes.Equal(published, input) {
		t.Fatalf("Lightbox altered source bytes: %v / %v", err, inputErr)
	}
}
