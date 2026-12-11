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
		if err := view.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, view.Texts())
		}
		view.Frame()
	}
	click("Asset gallery view")
	click(assetListItemLabel(assets["tie-a.png"].ID, "tie-a.png"))
	second := requirePageButton(t, view, d, assetsPage, assetListItemLabel(assets["tie-b.png"].ID, "tie-b.png")).Bounds
	view.ClickAtWith(ui.Ctrl, second.X+second.W/2, second.Y+second.H/2)
	view.Frame()
	click("Edit metadata")
	awaitInspectorReady(t, d, dispatch, view)
	if !view.HasText("2 selected assets") || !view.HasText("Mixed prompts") {
		t.Fatalf("Inspector did not load the selected Assets: %q", view.Texts())
	}
	for _, name := range []string{"Rename file", "Move file", "Compress copy", "Replace original", "Show in Folders", "Show in file manager", "Reuse prompt"} {
		if _, found := view.Access(name); found {
			t.Fatalf("multi-asset Inspector exposes a single-file action: %s", name)
		}
	}

	click("New tag")
	view.Type("reviewed")
	click("Add tag")
	awaitInspectorReady(t, d, dispatch, view)
	if !view.HasText("reviewed · 2 of 2") {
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
	click("Close Inspector")
	if d.selectedID != assets["tie-a.png"].ID || !slices.Equal(d.selectedAssetIDs, []int64{assets["tie-b.png"].ID}) {
		t.Fatalf("Inspector changed the Gallery selection: %d %v", d.selectedID, d.selectedAssetIDs)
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
