package nativeui

import (
	"reflect"
	"testing"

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
	seen := 0
	if cachedPreviewFixtureSupported() {
		seen = 1
	}
	awaitCanvasPosters(t, desktop, dispatcher, tester, seen, 2)
	if seen == 1 && desktop.canvasPosterOnUI(key) == nil {
		t.Fatal("old Canvas card did not display its cached poster")
	}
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
	click("Rename file")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("renamed-b.png")
	click("Rename")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if !tester.HasText("Renamed to renamed-b.png.") {
		t.Fatalf("Canvas rename did not finish: %q", tester.Texts())
	}
	click("Close Inspector")
	awaitCanvasPosters(t, desktop, dispatcher, tester, 0, 2)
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
	if currentDemand != next || oldMatches || desktop.canvasPosterOnUI(key) != nil {
		t.Fatal("renamed card reused a poster from the old path")
	}
}
