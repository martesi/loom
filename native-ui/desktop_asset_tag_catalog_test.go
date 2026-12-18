package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestLargeAssetTagCatalogCoalescesAndWarnsWithoutBlockingUI(t *testing.T) {
	d := NewDesktop(nil)
	t.Cleanup(func() { closeDesktopAndWait(t, d) })
	dispatcher := newQueuedDispatcher()
	d.attachDispatcher(dispatcher)
	rows := func(prefix string) []service.LibraryRow {
		out := make([]service.LibraryRow, 9000)
		for i := range out {
			out[i].Tags = []string{fmt.Sprintf("%s-%03d", prefix, i%250)}
		}
		return out
	}
	first, next := rows("old"), rows("new")
	var stale *assetTagCatalogRequest
	d.runOnUI(func() {
		d.workspace = &WorkspaceData{Assets: first}
		d.requestAssetTagCatalogOnUI()
		stale = d.assetTagCatalogRequest
		d.workspace = &WorkspaceData{Assets: next}
		d.requestAssetTagCatalogOnUI()
	})
	if stale == nil || stale.ctx.Err() == nil {
		t.Fatal("the superseded request was not cancelled")
	}
	// Hold the first completion in the dispatcher so the second request's
	// slow notice fires without relying on machine or fixture speed.
	timeout := time.After(3 * time.Second)
	for {
		var slow bool
		d.runOnUI(func() { slow = d.repositoryFocusNoticeOnUI() == &assetTagSlowNotice })
		if slow {
			break
		}
		select {
		case <-timeout:
			t.Fatal("pending catalog never notified")
		case <-time.After(10 * time.Millisecond):
		}
	}
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetTagCatalogRequest != nil }, nil, "latest tag catalog")
	if got := len(d.tagFilterCatalog.options); got != 250 || d.tagFilterCatalog.options[249].name != "new-249" {
		t.Fatalf("catalog published stale or missing choices: %d", got)
	}
	if d.repositoryFocusNoticeOnUI() != nil {
		t.Fatal("slow notice remained after choices were ready")
	}
}

func TestFloatingTagPagesReachChoicesBeyondFormerLimit(t *testing.T) {
	tags := make([]string, 140)
	for i := range tags {
		tags[i] = fmt.Sprintf("Tag %03d", i)
	}
	catalog := buildAssetTagFilterCatalog([]service.LibraryRow{{Tags: tags}})
	d := &Desktop{}
	view := ui.NewTester(func() {
		page := ui.NewSignal(0)
		ui.Dynamic(func() { d.renderFilterChips(workspaceActions{TagFilterCatalog: catalog}, func() {}, page) })
	}, 680, 700)
	view.Frame()
	if !view.HasText("Tag 000") || view.HasText("Tag 139") {
		t.Fatal("first page rendered the wrong range")
	}
	for range 5 {
		if err := view.Click("Next tags"); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	if !view.HasText("Tag 139") || view.HasText("Tag 000") {
		t.Fatal("final page lost later tag choices")
	}
}

func TestFloatingTagPageKeepsSelectedOffPageTagRemovable(t *testing.T) {
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	path, images := seedChronologicalAssets(t)
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 50 {
		tag, err := repo.FindOrCreateTag(fmt.Sprintf("Tag %03d", i))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.AddImageTag(images["oldest.png"].ID, tag); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	d, dispatch, tester := openArchivedAssetBrowser(t, path)
	awaitRepositoryPhase(t, dispatch, func() bool { return d.assetTagCatalogRequest != nil }, tester.Frame, "tag catalog")
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	clickDrawerPaletteControl(t, tester, "Filter assets")
	clickDrawerPaletteControl(t, tester, "Paired")
	clickDrawerPaletteControl(t, tester, "Tag 000")
	if !d.currentAssetTagCatalog().selected["Tag 000"] {
		t.Fatal("selecting the chip did not activate its exact tag")
	}
	clickDrawerPaletteControl(t, tester, "Next tags")
	if _, shown := tester.AccessByRole(ui.RoleToggleButton, "Tag 024"); !shown {
		t.Fatal("page two choices did not mount")
	}
	if _, shown := tester.AccessByRole(ui.RoleToggleButton, "Tag 001"); shown {
		t.Fatal("an unchecked prior-page choice was mounted")
	}
	if chip, found := tester.AccessByRole(ui.RoleToggleButton, "Tag 000"); !found || !chip.Checked {
		t.Fatal("paging hid the active tag and its individual removal control")
	}
	tester.Resize(float32(1100), float32(780))
	tester.Frame()
	if err := tester.Focus("Tag 000"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.currentAssetTagCatalog().selected["Tag 000"] || d.pairingFilter != pairingPaired {
		t.Fatal("removing the off-page tag changed an unrelated filter or left the tag active")
	}
	if _, found := tester.AccessByRole(ui.RoleToggleButton, "Tag 024"); !found {
		t.Fatal("removing the tag reset the page")
	}
	if _, found := tester.AccessByRole(ui.RoleToggleButton, "Tag 000"); found {
		t.Fatal("unselected off-page tag remained mounted")
	}
}
