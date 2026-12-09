package main

import (
	"crypto/sha256"
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFixtureImagesAreUnique(t *testing.T) {
	seen := make(map[[32]byte]int)
	for i := 0; i < 650; i++ {
		hash := sha256.Sum256(fixtureImage(i).Pix)
		if previous, ok := seen[hash]; ok {
			t.Fatalf("images %d and %d have identical pixels", previous, i)
		}
		seen[hash] = i
	}
}

func TestNewBoardUsesAndCleansConfiguredTempRoot(t *testing.T) {
	tempRoot := t.TempDir()
	t.Setenv("TMPDIR", tempRoot)

	b := newBoard()
	fixtureDir := b.fixtureDir
	if filepath.Dir(fixtureDir) != tempRoot {
		t.Fatalf("fixture directory %q is not inside configured temp root %q", fixtureDir, tempRoot)
	}
	if _, err := os.Stat(filepath.Join(fixtureDir, "image-0.png")); err != nil {
		t.Fatalf("fixture was not created in isolated temp root: %v", err)
	}
	b.cleanup()
	if _, err := os.Stat(fixtureDir); !os.IsNotExist(err) {
		t.Fatalf("fixture directory remains after cleanup: %v", err)
	}
}

func TestInvalidDiskFixtureFallsBackToSyntheticImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.png")
	if err := os.WriteFile(path, []byte("not a PNG"), 0o600); err != nil {
		t.Fatal(err)
	}
	fallback := fixtureFromPNG(path, 7)
	if fallback.Bounds().Dx() != 48 || fallback.Bounds().Dy() != 32 {
		t.Fatalf("fallback dimensions = %v, want 48×32", fallback.Bounds())
	}
	want := fixtureImage(7)
	if got := sha256.Sum256(fallback.(*image.RGBA).Pix); got != sha256.Sum256(want.Pix) {
		t.Fatal("fallback pixels differ from deterministic synthetic source")
	}
}

func TestFixtureAndCameraOperations(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	if len(b.images) != 650 || len(b.edges) != 458 {
		t.Fatalf("fixture sizes = %d images, %d edges", len(b.images), len(b.edges))
	}
	b.width, b.height = 1100, 760
	b.fit()
	before := b.world(point{440, 300})
	b.zoomAt(point{440, 300}, 1.3)
	after := b.world(point{440, 300})
	if math.Abs(float64(before.x-after.x)) > .001 || math.Abs(float64(before.y-after.y)) > .001 {
		t.Fatalf("anchored zoom moved world point: before=%+v after=%+v", before, after)
	}
	x, y := b.x, b.y
	b.input(ui.InputEvent{Kind: ui.InputPointerDown, Button: 2, X: 300, Y: 200})
	b.input(ui.InputEvent{Kind: ui.InputPointerMove, Button: 2, X: 305, Y: 207})
	b.input(ui.InputEvent{Kind: ui.InputPointerUp, Button: 2, X: 305, Y: 207})
	if b.x == x || b.y == y {
		t.Fatal("pointer drag did not pan camera")
	}
}

func TestRoutedGestures(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	tt := ui.NewTester(b.view, 1100, 760)
	tt.Press(5, 700)
	tt.Release(5, 700)
	x, y, zoom := b.x, b.y, b.zoom
	tt.Press(20, 25)
	tt.Move(270, 130)
	tt.Release(270, 130)
	if b.x != x || b.y != y || !b.selected[0] || !b.selected[1] {
		t.Fatalf("marquee: camera=(%v,%v), selection=%v", b.x, b.y, b.selected)
	}
	for _, button := range []int{1, 2} {
		x, y = b.x, b.y
		tt.PressButton(button, 300, 300)
		tt.Move(310, 315)
		tt.ReleaseButton(button, 310, 315)
		if b.x != x+10 || b.y != y+15 || b.zoom != zoom {
			t.Fatalf("button %d pan: (%v,%v,%v)", button, b.x, b.y, b.zoom)
		}
	}
	x, y = b.x, b.y
	tt.KeyDown(ui.KeySpace)
	tt.Press(300, 300)
	tt.Move(310, 315)
	tt.Release(310, 315)
	tt.KeyUp(ui.KeySpace)
	if b.x != x+10 || b.y != y+15 {
		t.Fatalf("space pan: (%v,%v)", b.x, b.y)
	}
	x, y = b.x, b.y
	tt.Scroll(300, 300, 12, 18)
	if b.x != x-12 || b.y != y-18 {
		t.Fatalf("scroll pan: (%v,%v)", b.x, b.y)
	}
	anchor := point{300, 300}
	before := b.world(anchor)
	tt.Pinch(anchor.x, anchor.y, 1.2)
	after := b.world(anchor)
	if b.zoom <= zoom || math.Abs(float64(before.x-after.x)) > .001 || math.Abs(float64(before.y-after.y)) > .001 {
		t.Fatalf("pinch: zoom=%v before=%v after=%v", b.zoom, before, after)
	}
	beforeFit := b.zoom
	tt.Key(ui.Shift, ui.Key1)
	if b.zoom == beforeFit || b.pendingFit {
		t.Fatalf("Shift+1 fit failed: zoom=%v pending=%v", b.zoom, b.pendingFit)
	}
}

func TestDiskBackedCameraResetLastIntentAndReopen(t *testing.T) {
	dir := t.TempDir()
	b := newBoardInDir(dir)
	tt := ui.NewTester(b.view, 1100, 760)
	tt.ClickAt(5, 700)
	tt.Scroll(300, 300, 12, 18)
	if b.x != 24 || b.y != 18 {
		t.Fatalf("routed scroll camera = (%v,%v), want (24,18)", b.x, b.y)
	}
	tt.Key(ui.Shift, ui.Key1)
	centerBefore := b.world(point{550, 380})
	tt.KeyAt(ui.Ctrl, ui.Key0)
	centerAfter := b.world(point{550, 380})
	if b.zoom != 1 || math.Abs(float64(centerBefore.x-centerAfter.x)) > .001 || math.Abs(float64(centerBefore.y-centerAfter.y)) > .001 {
		t.Fatalf("last reset intent failed to preserve viewport center: before=%v after=%v zoom=%v", centerBefore, centerAfter, b.zoom)
	}
	if _, err := os.Stat(filepath.Join(dir, "image-0.png")); err != nil {
		t.Fatalf("synthetic image fixture is not disk-backed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "camera.json")); err != nil {
		t.Fatalf("camera intent was not persisted: %v", err)
	}
	reopened := newBoardInDir(dir)
	if reopened.x != b.x || reopened.y != b.y || reopened.zoom != b.zoom {
		t.Fatalf("reopened camera=(%v,%v,%v), want (%v,%v,%v)", reopened.x, reopened.y, reopened.zoom, b.x, b.y, b.zoom)
	}
}

func TestRoutedCameraGesturesSupersedePendingLayoutIntents(t *testing.T) {
	intents := []string{"fit", "recenter", "reset"}
	gestures := []string{"scroll", "pinch", "pan"}
	for _, intent := range intents {
		for _, gesture := range gestures {
			t.Run(intent+"-then-"+gesture, func(t *testing.T) {
				b := newBoardInDir(t.TempDir())
				b.deferLayout = true
				tt := ui.NewTester(b.view, 1100, 760)
				tt.ClickAt(5, 700)
				switch intent {
				case "fit":
					tt.Key(ui.Shift, ui.Key1)
				case "recenter":
					at := b.screen(b.center(0))
					tt.ClickAt(at.x, at.y)
					tt.Key(0, ui.KeyC)
				case "reset":
					tt.KeyAt(ui.Ctrl, ui.Key0)
				}
				if !(b.pendingFit || b.pendingCenter != nil || b.pendingReset) {
					t.Fatalf("%s did not wait for layout", intent)
				}
				switch gesture {
				case "scroll":
					tt.Scroll(300, 300, 10, 8)
				case "pinch":
					tt.Pinch(300, 300, 1.2)
				case "pan":
					tt.PressButton(1, 300, 300)
					tt.Move(310, 310)
					tt.ReleaseButton(1, 310, 310)
				}
				if b.pendingFit || b.pendingCenter != nil || b.pendingReset {
					t.Fatalf("%s gesture left a stale camera intent", gesture)
				}
				want := pointCamera{b.x, b.y, b.zoom}
				b.deferLayout = false
				tt.Move(5, 700)
				if b.width != 1100 || b.height != 760 {
					t.Fatalf("layout did not arrive: %vx%v", b.width, b.height)
				}
				if got := (pointCamera{b.x, b.y, b.zoom}); got != want {
					t.Fatalf("layout overrode the later gesture: got=%+v want=%+v", got, want)
				}
			})
		}
	}
}

func TestViewEditTransitionKeepsCamera(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.x, b.y, b.zoom = 91, -42, .83
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV})
	if !b.viewMode || b.x != 91 || b.y != -42 || b.zoom != .83 {
		t.Fatalf("View transition changed camera: mode=%v camera=(%v,%v,%v)", b.viewMode, b.x, b.y, b.zoom)
	}
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV})
	if b.viewMode || b.x != 91 || b.y != -42 || b.zoom != .83 {
		t.Fatalf("Edit transition changed camera: mode=%v camera=(%v,%v,%v)", b.viewMode, b.x, b.y, b.zoom)
	}
}

func TestFitWaitsForSizeAndOverridesPendingRecenter(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.recenter(point{100, 200})
	if b.pendingCenter == nil {
		t.Fatal("recenter without dimensions should wait")
	}
	b.fit()
	if !b.pendingFit || b.pendingCenter != nil {
		t.Fatal("fit must replace pending recenter")
	}
	b.x, b.y = 21, 33
	b.resize(900, 600)
	wantZoom := max(float32(.05), min(float32(4), min(float32(900-48)/float32(columns*(cardW+gapX)), float32(600-48)/float32(26*(cardH+gapY)))))
	wantX, wantY := (float32(900)-float32(columns*(cardW+gapX))*wantZoom)/2, (float32(600)-float32(26*(cardH+gapY))*wantZoom)/2
	if b.pendingFit || b.x != wantX || b.y != wantY || b.zoom != wantZoom {
		t.Fatalf("fit did not override pending recenter: %+v", b)
	}
	fitX, fitY, fitZoom := b.x, b.y, b.zoom
	b.resize(900, 600)
	if b.x != fitX || b.y != fitY || b.zoom != fitZoom {
		t.Fatal("stale recenter replaced fit")
	}
}

func TestPendingRecenterAppliesWhenReady(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.recenter(point{100, 200})
	b.resize(900, 600)
	if b.pendingCenter != nil || b.x != 450-100*b.zoom || b.y != 300-200*b.zoom {
		t.Fatalf("pending recenter not applied: x=%v y=%v", b.x, b.y)
	}
}

func TestNegativeWorldCoordinatesMiss(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	for _, p := range []point{{-.1, 0}, {0, -.1}, {-172, 0}, {0, -128}} {
		if id := b.index(b.screen(p)); id != -1 {
			t.Errorf("world point %+v hit image %d", p, id)
		}
	}
}
