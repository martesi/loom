package nativeui

import (
	"image/color"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeInspectorCreatesNamedPromptsWithCanonicalReuse(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Named Prompt Creation", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	writePNG(t, filepath.Join(fixture.path, "not-scanned.png"), color.RGBA{R: 130, A: 255})
	click := func(label string) {
		t.Helper()
		exposeInspectorControl(tester, label)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	typeField := func(label, value string) {
		t.Helper()
		click(label)
		tester.Type(value)
		tester.Frame()
		if field, found := tester.AccessNamed(label); !found || field.Value != value {
			t.Fatalf("%s = %q, want exact %q", label, field.Value, value)
		}
	}
	openPicker := func(image string) {
		t.Helper()
		click(assetListItemLabel(fixture.ids[image], image))
		openPaletteCommand(t, tester, "save prompt")
		awaitInspectorReady(t, desktop, dispatcher, tester)
		click("Reuse prompt")
		awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	}
	fill := func(name, text, negative string) {
		t.Helper()
		click("New prompt")
		typeField("Prompt name (optional)", name)
		typeField("Prompt text", text)
		typeField("Negative prompt (optional)", negative)
	}
	imageInfo := func(name string) *service.ImageInfo {
		t.Helper()
		info, err := (&service.ImageService{}).GetImage(fixture.path, fixture.ids[name])
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	create := func(image, name, text, negative, canonicalName string) *service.ImageInfo {
		t.Helper()
		openPicker(image)
		fill(name, text, negative)
		click("Create and attach")
		awaitInspectorReady(t, desktop, dispatcher, tester)
		if desktop.promptLibrary.open || !tester.HasText("Prompt attached.") || !tester.HasText("Name: "+canonicalName) ||
			!tester.HasText("Negative: "+negative) {
			t.Fatalf("picker did not return to refreshed Inspector: %q", tester.Texts())
		}
		info := imageInfo(image)
		if info.PromptID <= 0 || info.PromptName != canonicalName || info.PromptText != text || info.PromptNegative != negative {
			t.Fatalf("unexpected attachment: %+v", info)
		}
		click("Collapse Inspector shelf")
		return info
	}

	const text = "  same exact prompt  "
	const negative = "  avoid blur  "
	const distinctNegative = "  avoid glare  "
	click("Assets")
	original := create("a.png", "  Canonical  ", text, negative, "Canonical")
	distinct := create("b.png", "Other negative", text, distinctNegative, "Other negative")
	if distinct.PromptID == original.PromptID {
		t.Fatal("different negative prompt was deduplicated")
	}
	duplicate := create("b.png", "Ignore this name", text, negative, "Canonical")
	if duplicate.PromptID != original.PromptID {
		t.Fatal("duplicate text and negative did not attach the canonical row")
	}

	openPicker("b.png")
	fill("Discard me", "uncommitted", "discarded")
	stale := desktop.inspectorPromptCreateActionOnUI(desktop.inspector, desktop.promptLibrary.createDraft)
	desktop.runOnUI(func() {
		desktop.canvasDrawers.assetsSelection = []int64{fixture.ids["a.png"]}
		stale()
		desktop.canvasDrawers.assetsSelection = []int64{fixture.ids["b.png"]}
	})
	if desktop.inspector.busy {
		t.Fatal("old draft accepted a submit after selection changed")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if _, inspector := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); desktop.promptLibrary.open || !inspector {
		t.Fatalf("dismissal did not return to Inspector: %q", tester.Texts())
	}
	click("Reuse prompt")
	awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	click("New prompt")
	desktop.runOnUI(stale)
	if desktop.inspector.busy {
		t.Fatal("old draft accepted a submit in a new session")
	}
	if field, found := tester.AccessNamed("Prompt name (optional)"); !found || field.Value != "" {
		t.Fatalf("new prompt form retained discarded name: %q", field.Value)
	}
	click("Back to prompt library")
	if !tester.HasText("Canonical, 2 uses") || !tester.HasText("Other negative, 0 uses") {
		t.Fatalf("reopened library did not show canonical usage: %q", tester.Texts())
	}
	rows, err := (&service.PromptService{}).ListPrompts(fixture.path)
	if err != nil || len(rows) != 2 {
		t.Fatalf("duplicate or stale submit changed durable library: %+v, %v", rows, err)
	}
	images, err := (&service.LibraryService{}).ListImages(fixture.path, service.LibraryQuery{Status: "all"})
	if err != nil || len(images) != 2 {
		t.Fatalf("attachment refresh discovered unrelated files: %d rows, %v", len(images), err)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	click("Collapse Inspector shelf")
	openPromptLibraryFromToolbar(t, tester)
	awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	if _, found := tester.AccessByRole(ui.RoleButton, "New prompt"); found {
		t.Fatal("standalone browse exposed a create action")
	}
}
