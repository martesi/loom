package nativeui

import (
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestNativeInspectorRenameInvalidatesCanvasPoster(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Canvas Rename", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}},
		Edges: []chronolayout.Edge{{ID: "ab", Source: "a", Target: "b"}},
	}, nativeArrangeFixtureOptions{})
	id := fixture.ids["b.png"]
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := repo.GetImageByID(id)
	if closeErr := repo.Close(); err != nil || closeErr != nil {
		t.Fatalf("read Canvas fixture: %v, %v", err, closeErr)
	}
	seedPreviewCache(t, fixture.path, asset, canvasPosterTier)
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	old := desktop.workspace.Canvas
	oldImage := findCanvasImage(t, old, id)
	key := posterKey(oldImage)
	postersPending := func() bool {
		desktop.preview.mu.Lock()
		defer desktop.preview.mu.Unlock()
		return len(desktop.preview.canvasPosters.done) != 2
	}
	awaitPosters := func(checkCached bool) {
		t.Helper()
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
			drainQueuedUpdates(dispatcher)
			tester.Frame()
			// A cold miss (for example without FFmpeg) completes on the
			// worker without dispatching a bitmap or invalidating the UI.
			if !postersPending() && (!checkCached || desktop.canvasPosterOnUI(key) != nil) {
				return
			}
		}
		t.Fatal("Canvas poster work did not settle")
	}
	awaitPosters(cachedPreviewFixtureSupported())
	oldPoster := desktop.canvasPosterOnUI(key)
	desktop.preview.mu.Lock()
	oldWork := canvasPosterWork{key: key, repository: desktop.preview.repository, repoGen: desktop.preview.repoGen, epoch: desktop.preview.canvasPosters.epoch}
	desktop.preview.mu.Unlock()

	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	click(canvasAssetLabel(id, "b.png"))
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, desktop, dispatcher, tester)
	click("File path")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("renamed-b.png")
	click("Move or rename")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if !tester.HasText("Renamed to renamed-b.png.") {
		t.Fatalf("Canvas rename did not finish: %q", tester.Texts())
	}
	click("Collapse Inspector shelf")
	awaitPosters(false)
	next := desktop.workspace.Canvas
	image := findCanvasImage(t, next, id)
	if next == old || next.Layout != old.Layout || !reflect.DeepEqual(next.Relationships, old.Relationships) ||
		posterKey(image) != key || desktop.selectedID != id || image.FileName != "renamed-b.png" || image.ThumbURL == oldImage.ThumbURL ||
		findCanvasImage(t, old, id).FileName != "b.png" {
		t.Fatal("rename did not replace only the renamed card in a new Canvas snapshot")
	}
	desktop.preview.mu.Lock()
	oldMatches := desktop.preview.matchesCanvasPosterLocked(oldWork)
	currentDemand := desktop.preview.canvasPosters.scope.canvas
	desktop.preview.mu.Unlock()
	if currentDemand != next || oldMatches || oldPoster != nil && desktop.canvasPosterOnUI(key) == oldPoster {
		t.Fatal("renamed card reused a poster from the old path")
	}
}
