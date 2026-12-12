package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeInspectorEditSplitsSharedPromptInMountedLibrary(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Shared Prompt", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "alpha", Width: 100, Height: 90}, {ID: "beta", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	const shared = "  shared exact prompt  "
	const edited = "  edited unique prompt  "
	const negative = "  avoid blur  "
	alphaID, betaID := fixture.ids["alpha.png"], fixture.ids["beta.png"]
	api := &service.PromptService{}
	prior, err := api.CreateAndAttachPrompt(fixture.path, alphaID, "Shared prompt", shared, negative)
	if err != nil {
		t.Fatal(err)
	}
	if err := api.AttachPrompt(fixture.path, betaID, prior.ID); err != nil {
		t.Fatal(err)
	}

	desktop, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	click := func(label string) {
		t.Helper()
		exposeInspectorControl(tester, label)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	requireEditor := func(value string) {
		t.Helper()
		if field, found := tester.AccessNamed("Prompt text"); !found || field.Value != value {
			t.Fatalf("Inspector prompt = %q, want %q; %q", field.Value, value, tester.Texts())
		}
	}
	click("Assets")
	click(assetListItemLabel(alphaID, "alpha.png"))
	openPaletteCommand(t, tester, "save prompt")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	requireEditor(shared)
	click("Prompt text")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type(edited)
	click("Save prompt")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	requireEditor(edited)
	if !tester.HasText("Metadata saved.") {
		t.Fatalf("Inspector did not confirm the edit: %q", tester.Texts())
	}
	click("Collapse Inspector shelf")

	openPromptLibraryFromToolbar(t, tester)
	awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	replacePromptLibrarySearch(t, tester, "SHARED EXACT")
	click("Shared prompt, 1 uses")
	if desktop.promptLibrary.selectedID != prior.ID || !tester.HasText("Used 1 times") || !tester.HasText(shared) || !tester.HasText(negative) {
		t.Fatalf("shared record changed after editing one attachment: %q", tester.Texts())
	}
	replacePromptLibrarySearch(t, tester, "edited unique")
	click(edited + ", 1 uses")
	if desktop.promptLibrary.selectedID == prior.ID || !tester.HasText("Used 1 times") || !tester.HasText(negative) {
		t.Fatalf("edited record is not independently visible with its negative text: %q", tester.Texts())
	}
	editedID := desktop.promptLibrary.selectedID
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	click(assetListItemLabel(betaID, "beta.png"))
	openPaletteCommand(t, tester, "save prompt")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	requireEditor(shared)
	images := &service.ImageService{}
	for _, item := range []struct {
		imageID, promptID int64
		text              string
	}{{alphaID, editedID, edited}, {betaID, prior.ID, shared}} {
		image, err := images.GetImage(fixture.path, item.imageID)
		if err != nil || image.PromptID != item.promptID || image.PromptText != item.text || image.PromptNegative != negative {
			t.Fatalf("SQLite attachment = %+v, err=%v; want %+v with negative %q", image, err, item, negative)
		}
	}
}
