package nativeui

import (
	"image/color"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeInspectorReusesPromptWithScopedSQLiteAttachments(t *testing.T) {
	layout := chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}},
	}
	first := seedNativeArrangeFixture(t, "Prompt Reuse Origin", layout, nativeArrangeFixtureOptions{})
	second := seedNativeArrangeFixture(t, "Prompt Reuse Destination", layout, nativeArrangeFixtureOptions{})
	api := &service.PromptService{}
	seed := func(fixture nativeArrangeFixture, image, name, text, negative string) *service.PromptInfo {
		t.Helper()
		result, err := api.CreateAndAttachPrompt(fixture.path, fixture.ids[image], name, text, negative)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	shared := seed(first, "a.png", "Shared prompt", "  original exact text  ", "  avoid blur  ")
	replaced := seed(first, "b.png", "Prior Beta prompt", "prior Beta text", "old negative")
	otherAlphaFile, otherBetaFile := "a.png", "b.png"
	if second.ids[otherBetaFile] != first.ids["b.png"] {
		otherAlphaFile, otherBetaFile = otherBetaFile, otherAlphaFile
	}
	otherA := seed(second, otherAlphaFile, "Destination Alpha", "other alpha text", "other alpha negative")
	otherB := seed(second, otherBetaFile, "Destination Beta", "other beta text", "other beta negative")
	if first.ids["b.png"] != second.ids[otherBetaFile] || shared.ID != otherA.ID || replaced.ID != otherB.ID {
		t.Fatal("fixture does not have overlapping repository-local IDs")
	}

	desktop, dispatcher, tester := openArchivedAssetBrowser(t, first.path)
	click := func(label string) {
		t.Helper()
		exposeInspectorControl(tester, label)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	openPicker := func(id int64, name string) {
		t.Helper()
		click(assetListItemLabel(id, name))
		openPaletteCommand(t, tester, "save prompt")
		awaitInspectorReady(t, desktop, dispatcher, tester)
		click("Reuse prompt")
		awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
		if _, found := tester.AccessByRole(ui.RoleDialog, "Prompt library"); !found {
			t.Fatalf("Inspector did not open the picker: %q", tester.Texts())
		}
		if !tester.Focused("Search prompts") {
			t.Fatal("the attachment picker did not take focus from the drawer")
		}
	}
	assertAttachment := func(fixture nativeArrangeFixture, imageName string, want *service.PromptInfo) {
		t.Helper()
		image, err := (&service.ImageService{}).GetImage(fixture.path, fixture.ids[imageName])
		if err != nil || image.PromptID != want.ID || image.PromptName != want.Name ||
			image.PromptText != want.Text || image.PromptNegative != want.Negative {
			t.Fatalf("%s attachment = %+v, %v; want %+v", imageName, image, err, want)
		}
	}

	click("Assets")
	openPicker(first.ids["b.png"], "b.png")
	writePNG(t, filepath.Join(first.path, "keep-unregistered.png"), color.RGBA{R: 130, A: 255})
	replacePromptLibrarySearch(t, tester, "AVOID BLUR")
	click("Shared prompt, 1 uses")
	if !tester.HasText(shared.Text) || !tester.HasText(shared.Negative) {
		t.Fatalf("selected prompt details are incomplete: %q", tester.Texts())
	}
	click("Use prompt action")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if desktop.promptLibrary.open || !tester.HasText("Prompt attached.") || !tester.HasText("Name: "+shared.Name) ||
		!tester.HasText("Negative: "+shared.Negative) {
		t.Fatalf("picker did not return to refreshed Inspector: %q", tester.Texts())
	}
	if field, found := tester.AccessNamed("Prompt text"); !found || field.Value != shared.Text {
		t.Fatalf("Inspector text = %q, want exact text %q", field.Value, shared.Text)
	}
	assertAttachment(first, "a.png", shared)
	assertAttachment(first, "b.png", shared)
	rows, err := (&service.LibraryService{}).ListImages(first.path, service.LibraryQuery{Status: "all"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("attachment refresh discovered unrelated files: %d rows, %v", len(rows), err)
	}
	click("Collapse Inspector shelf")
	openPromptLibraryFromToolbar(t, tester)
	awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	if !tester.HasText("Shared prompt, 2 uses") || !tester.HasText("Prior Beta prompt, 0 uses") {
		t.Fatalf("browse did not show the changed usage without modifying either record: %q", tester.Texts())
	}
	if _, found := tester.AccessByRole(ui.RoleButton, "Use prompt action"); found {
		t.Fatal("the browse-only library exposed an attachment control")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	openPicker(first.ids["b.png"], "b.png")
	click("Prior Beta prompt, 0 uses")
	staleUse := desktop.inspectorPromptUseActionOnUI("")
	if staleUse == nil {
		t.Fatal("expected a captured current picker callback")
	}

	desktop.runOnUI(func() {
		desktop.canvasDrawers.assetsSelection = []int64{first.ids["a.png"]}
		staleUse(replaced.ID)
		desktop.canvasDrawers.assetsSelection = []int64{first.ids["b.png"]}
	})
	if desktop.inspector.busy {
		t.Fatal("the old picker admitted an attachment after a selection change")
	}
	assertAttachment(first, "b.png", shared)

	// Change repository before the old callback reaches the UI owner. Build
	// a real second picker with the same image and prompt numbers.
	desktop.openRepository(second.path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	click("Assets")
	openPicker(second.ids[otherBetaFile], otherBetaFile)
	click("Destination Beta, 1 uses")
	desktop.runOnUI(func() { staleUse(otherB.ID) })
	waitInspectorWorker(t, desktop)
	if desktop.inspector.busy {
		t.Fatal("the prior repository callback admitted an attachment")
	}
	assertAttachment(first, "b.png", shared)
	assertAttachment(second, otherAlphaFile, otherA)
	assertAttachment(second, otherBetaFile, otherB)
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	_, inspectorVisible := tester.AccessByRole(ui.RoleRegion, "Inspector drawer")
	if desktop.promptLibrary.open || !inspectorVisible || desktop.inspector == nil {
		t.Fatalf("cancel did not return to the active Inspector without writing: %q", tester.Texts())
	}
}
