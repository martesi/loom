package nativeui

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeInspectorEditsTheCurrentCanvasSelection(t *testing.T) {
	desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	path, ids := fixture.path, fixture.ids
	tags, prompts, images := &service.TagService{}, &service.PromptService{}, &service.ImageService{}
	if _, err := tags.AddTag(path, ids["a.png"], "partial"); err != nil {
		t.Fatal(err)
	}
	if _, err := prompts.CreateAndAttachPrompt(path, ids["a.png"], "First title", "first prompt", "first negative"); err != nil {
		t.Fatal(err)
	}
	if _, err := prompts.CreateAndAttachPrompt(path, ids["b.png"], "Second title", "second prompt", "second negative"); err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		exposeInspectorControl(tester, label)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	await := func(expected string) {
		t.Helper()
		timer := time.NewTimer(4 * time.Second)
		defer timer.Stop()
		for !slices.Contains(tester.Texts(), expected) {
			select {
			case update := <-dispatcher.updates:
				update()
				tester.Frame()
			case <-timer.C:
				t.Fatalf("waiting for %q: %q", expected, tester.Texts())
			}
		}
	}
	assertTags := func(file string, want ...string) {
		t.Helper()
		found, err := tags.TagsForImage(path, ids[file])
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, 0, len(found))
		for _, tag := range found {
			names = append(names, tag.Name)
		}
		if !slices.Equal(names, want) {
			t.Fatalf("SQLite tags for %s: %v, want %v", file, names, want)
		}
	}
	assertPrompt := func(file, name, value, negative string) {
		t.Helper()
		image, err := images.GetImage(path, ids[file])
		if err != nil {
			t.Fatal(err)
		}
		if image.PromptName != name || image.PromptText != value || image.PromptNegative != negative {
			t.Fatalf("SQLite prompt for %s: %q %q %q", file, image.PromptName, image.PromptText, image.PromptNegative)
		}
	}

	click(canvasAssetLabel(ids["a.png"], "a.png"))
	b := canvasPointerCard(t, tester, fixture, "b.png", false)
	testerClickAtWith(tester, ui.Shift, ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("add tag")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	await("partial — 1 of 2 assets")
	await("Mixed prompts")
	if _, found := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); !found {
		t.Fatal("palette did not open Inspector")
	}
	field, ok := tester.AccessNamed("Prompt text")
	save, found := tester.AccessByRole(ui.RoleButton, "Save prompt")
	if !ok || field.Value != "" || !found || !save.Disabled {
		t.Fatalf("mixed prompts must remain untouched: field=%+v Save=%+v", field, save)
	}

	if !tester.Focused("New tag") {
		t.Fatal("Add tag from the palette did not focus the Inspector tag field")
	}
	tester.Type(" shared ")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	await("shared — All selected assets")
	assertTags("a.png", "partial", "shared")
	assertTags("b.png", "shared")
	assertTags("c.png")
	if _, found := tester.AccessByRole(ui.RoleButton, "Remove tag partial"); found {
		t.Fatal("the Wails Inspector tag summary has no inline removal")
	}

	click("Prompt text")
	tester.Type("replacement")
	assertPrompt("a.png", "First title", "first prompt", "first negative")
	assertPrompt("b.png", "Second title", "second prompt", "second negative")
	click("Save prompt")
	await("Replace prompts for all selected assets?")
	click("Cancel prompt change")
	assertPrompt("a.png", "First title", "first prompt", "first negative")
	click("Save prompt")
	click("Confirm prompt save")
	await("Metadata saved.")
	assertPrompt("a.png", "", "replacement", "first negative")
	assertPrompt("b.png", "", "replacement", "second negative")
	assertPrompt("c.png", "", "", "")
	click("Collapse Inspector shelf")
	if _, found := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); found {
		t.Fatal("Inspector did not close")
	}
	canvasPointerCard(t, tester, fixture, "a.png", true)
	canvasPointerCard(t, tester, fixture, "b.png", true)

	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("@shared")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	if assets := desktop.paletteAssetSearch.assets; len(assets) != 2 {
		t.Fatalf("palette did not find the two newly tagged assets: %+v", assets)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	click("Assets")
	click(assetListItemLabel(ids["c.png"], "c.png"))
	openPaletteCommand(t, tester, "add tag")
	await("c.png")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	click("New tag")
	tester.Type("solo")
	click("Add to selected assets")
	await("solo — All selected assets")
	assertTags("c.png", "solo")

	// Hold the real service read's queued UI callback before it can admit
	// a write. Changing selection at this boundary must discard the edit.
	click("New tag")
	tester.Type("old-selection")
	click("Add to selected assets")
	waitInspectorWorker(t, desktop)
	if desktop.inspector == nil || !desktop.inspector.busy || len(dispatcher.updates) == 0 {
		t.Fatal("expected a queued Inspector admission after the real read")
	}
	assertTags("c.png", "solo")
	stale := desktop.inspector
	click(assetListItemLabel(ids["a.png"], "a.png"))
	drainInspectorUpdates(dispatcher)
	waitInspectorWorker(t, desktop)
	tester.Frame()
	if desktop.inspector == stale {
		t.Fatal("stale Inspector draft remained active after a selection change")
	}
	assertTags("a.png", "partial", "shared")
	assertTags("c.png", "solo")

	other, otherAsset, _ := seedCachedPreviewRepositoryAt(t, filepath.Join(t.TempDir(), "Other repository"))
	var overlapping string
	for file, id := range ids {
		if id == otherAsset.ID {
			overlapping = file
			break
		}
	}
	if overlapping == "" {
		t.Fatal("fixture requires an overlapping asset ID across repositories")
	}
	click(assetListItemLabel(otherAsset.ID, overlapping))
	awaitInspectorReady(t, desktop, dispatcher, tester)
	click("New tag")
	tester.Type("old-repository")
	click("Add to selected assets")
	waitInspectorWorker(t, desktop)
	if desktop.inspector == nil || !desktop.inspector.busy || len(dispatcher.updates) == 0 {
		t.Fatal("expected a queued Inspector admission after the real read")
	}
	// The old and new workspaces have the same image ID; only repository and
	// generation differ. Inspect both SQLite stores after releasing the read.
	desktop.openRepository(other)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.runOnUI(func() { desktop.selectAssetOnUI(otherAsset.ID) })
	drainInspectorUpdates(dispatcher)
	waitInspectorWorker(t, desktop)
	tester.Frame()
	if desktop.inspector != nil {
		t.Fatal("repository switch left an old Inspector draft active")
	}
	for file := range ids {
		assetTags, err := tags.TagsForImage(path, ids[file])
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range assetTags {
			if tag.Name == "old-repository" {
				t.Fatalf("repository switch allowed the admitted draft to tag %s", file)
			}
		}
	}

	assertTags("a.png", "partial", "shared")
	otherTags, err := tags.TagsForImage(other, otherAsset.ID)
	if err != nil || len(otherTags) != 0 {
		t.Fatalf("stale draft changed the new repository: %v (%v)", otherTags, err)
	}
}

func awaitInspectorReady(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for desktop.inspector != nil && desktop.inspector.busy {
		select {
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case <-timer.C:
			t.Fatal("Inspector did not finish loading")
		}
	}
	if desktop.inspector == nil || len(desktop.inspector.records) == 0 {
		t.Fatalf("Inspector did not read selected records: %q", tester.Texts())
	}
}

// The queued test dispatcher does not run UI callbacks on its own. After
// Wait returns the read is complete, but the write is still unadmitted.
func waitInspectorWorker(t *testing.T, desktop *Desktop) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		desktop.noOwnerWork.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("Inspector worker did not finish its current stage")
	}
}

func drainInspectorUpdates(dispatcher *queuedDispatcher) {
	for {
		select {
		case update := <-dispatcher.updates:
			update()
		default:
			return
		}
	}
}
