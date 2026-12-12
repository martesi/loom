package nativeui

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeInspectorEditsSelectedAssetsInGallery(t *testing.T) {
	path, assets := seedAssetSortAssets(t)
	images := &service.ImageService{}
	prompts := &service.PromptService{}
	for name, prompt := range map[string]string{"tie-a.png": "first", "tie-b.png": "second"} {
		if _, err := prompts.CreateAndAttachPrompt(path, assets[name].ID, "", prompt, "keep "+prompt); err != nil {
			t.Fatal(err)
		}
	}
	d, dispatch, view := openArchivedAssetBrowser(t, path)
	click := func(label string) {
		t.Helper()
		view.Advance(time.Second)
		exposeInspectorControl(view, label)
		if err := view.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, view.Texts())
		}
		view.Frame()
	}
	click("Assets")
	click("Asset gallery view")
	first := assetListItemLabel(assets["tie-a.png"].ID, "tie-a.png")
	secondLabel := assetListItemLabel(assets["tie-b.png"].ID, "tie-b.png")
	exposeMetadataJourneyControl(view, "Asset gallery", first)
	click(first)
	exposeMetadataJourneyControl(view, "Asset gallery", secondLabel)
	secondRow, found := view.AccessByRole(ui.RoleButton, secondLabel)
	if !found || secondRow.Offscreen {
		t.Fatal("second asset not visible in the Gallery")
	}
	second := secondRow.Bounds
	testerClickAtWith(view, ui.Ctrl, ui.Point{X: second.X + second.W/2, Y: second.Y + second.H/2})
	view.Frame()
	openPaletteCommand(t, view, "add tag")
	awaitInspectorReady(t, d, dispatch, view)
	if !view.HasText("2 assets selected") || !view.HasText("Mixed prompts") {
		t.Fatalf("Inspector did not load the selected Assets: %q", view.Texts())
	}
	for _, name := range []string{"Rename file", "Move file", "Compress copy", "Replace original", "Show in Folders", "Show in file manager", "Reuse prompt"} {
		if _, found := view.AccessNamed(name); found {
			t.Fatalf("multi-asset Inspector exposes a single-file action: %s", name)
		}
	}

	click("New tag")
	view.Type("reviewed")
	click("Add to selected assets")
	awaitInspectorReady(t, d, dispatch, view)
	if !view.HasText("reviewed — All selected assets") {
		t.Fatalf("bulk tag did not update Inspector: %q", view.Texts())
	}
	click("Prompt text")
	view.Type("replacement")
	click("Save prompt")
	if !view.HasText("Replace prompts for all selected assets?") {
		t.Fatalf("bulk prompt did not ask for confirmation: %q", view.Texts())
	}
	click("Confirm prompt save")
	awaitInspectorReady(t, d, dispatch, view)
	click("Collapse Inspector shelf")
	if !slices.Equal(d.canvasDrawers.assetsSelection, []int64{assets["tie-a.png"].ID, assets["tie-b.png"].ID}) {
		t.Fatalf("Inspector changed the Gallery selection: %v", d.canvasDrawers.assetsSelection)
	}

	for name, asset := range assets {
		info, err := images.GetImage(path, asset.ID)
		if err != nil {
			t.Fatal(err)
		}
		tags, err := (&service.TagService{}).TagsForImage(path, asset.ID)
		if err != nil {
			t.Fatal(err)
		}
		wantNegative, selected := map[string]string{"tie-a.png": "keep first", "tie-b.png": "keep second"}[name]
		hasTag := slices.ContainsFunc(tags, func(tag service.TagInfo) bool { return tag.Name == "reviewed" })
		if selected != hasTag || selected && (info.PromptText != "replacement" || info.PromptNegative != wantNegative) ||
			!selected && info.PromptText != "" {
			t.Fatalf("unexpected SQLite metadata on %s: prompt=%q negative=%q tags=%v", name, info.PromptText, info.PromptNegative, tags)
		}
	}
}
