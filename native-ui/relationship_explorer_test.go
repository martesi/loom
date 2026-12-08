package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	_ "modernc.org/sqlite"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestRelationshipExplorerRealWorkspaceJourney(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "Synthetic relationship explorer")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"placed.png", "derived.png", "missing-source.png", "other-source.png", "archived.png", "empty.png"} {
		writePNG(t, filepath.Join(repoPath, name), color.RGBA{R: uint8(50 + i*20), G: 120, B: 180, A: 255})
	}
	for i := 0; i < 21; i++ {
		name := fmt.Sprintf("source-%02d.png", i)
		writePNG(t, filepath.Join(repoPath, name), color.RGBA{R: uint8(40 + i), G: 100, B: 160, A: 255})
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	ids := make(map[string]int64, len(images))
	for _, image := range images {
		ids[filepath.Base(image.FilePath)] = image.ID
	}
	placedID, derivedID := ids["placed.png"], ids["derived.png"]
	deepSourceID := ids["source-15.png"]
	missingID, otherID := ids["missing-source.png"], ids["other-source.png"]
	archivedID, emptyID := ids["archived.png"], ids["empty.png"]
	for name, id := range ids {
		if id <= 0 {
			_ = repo.Close()
			t.Fatalf("fixture image %q has invalid id %d", name, id)
		}
	}
	for id, x := range map[int64]float64{placedID: 48, emptyID: 340} {
		if err := repo.SetCanvasPosition(id, x, 64); err != nil {
			_ = repo.Close()
			t.Fatal(err)
		}
	}
	if err := repo.SetArchived(archivedID, true); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	otherTag, err := repo.FindOrCreateTag("other")
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	relatedTag, err := repo.FindOrCreateTag("related")
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	for _, assignment := range []struct{ imageID, tagID int64 }{
		{emptyID, otherTag}, {derivedID, relatedTag}, {derivedID, otherTag}, {otherID, otherTag}, {missingID, relatedTag},
	} {
		if _, err := repo.AddImageTag(assignment.imageID, assignment.tagID); err != nil {
			_ = repo.Close()
			t.Fatal(err)
		}
	}
	for _, relation := range [][2]int64{
		{placedID, derivedID}, {missingID, derivedID}, {otherID, derivedID},
		{archivedID, derivedID}, {placedID, archivedID},
	} {
		if _, err := repo.LinkSource(relation[0], relation[1]); err != nil {
			_ = repo.Close()
			t.Fatal(err)
		}
	}
	for i := 0; i < 21; i++ {
		name := fmt.Sprintf("source-%02d.png", i)
		if _, err := repo.LinkSource(ids[name], derivedID); err != nil {
			_ = repo.Close()
			t.Fatal(err)
		}
	}
	var derivedImage store.Image
	for _, image := range images {
		if image.ID == derivedID {
			derivedImage = image
		}
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repoPath, "source-15.png")); err != nil {
		t.Fatal(err)
	}
	longPrompt := strings.Repeat("Synthetic prompt paragraph for scroll coverage. ", 80)
	if _, err := (&service.PromptService{}).CreateAndAttachPrompt(repoPath, derivedID, "Synthetic long prompt", longPrompt, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repoPath, "missing-source.png")); err != nil {
		t.Fatal(err)
	}
	cachePath := seedPreviewCache(t, repoPath, derivedImage, previewTier)
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1400, 900)
	windowBounds := ui.Rect{W: 1400, H: 900}
	if err := tester.Click(filepath.Base(repoPath)); err != nil {
		t.Fatalf("open synthetic repository from Recent: %v; texts=%q", err, tester.Texts())
	}
	if !desktop.loading || desktop.activeID == 0 {
		t.Fatal("Recent did not submit a repository navigation command")
	}
	awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.loading }, nil, "Relationship Explorer repository load")
	tester.Frame()
	if desktop.workspace == nil {
		t.Fatalf("repository did not load: %q", desktop.errorText)
	}
	observer := openReadOnlyDataVersion(t, filepath.Join(repoPath, ".loom", "db.sqlite"))
	baselineVersion := observer.dataVersion(t)

	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	requireDesktopPage(t, desktop, canvasPage)
	canvasRegion, canvasRegionFound := tester.AccessByRole(ui.RoleRegion, "Canvas relationships")
	if !canvasRegionFound || canvasRegion.Bounds.W <= 0 || canvasRegion.Bounds.H <= 0 ||
		!rectContainedBy(canvasRegion.Bounds, ui.Rect{W: 1400, H: 900}) {
		t.Fatalf("large-window Canvas scroll owner is outside the physical window: owner=%#v found=%v window=%#v",
			canvasRegion, canvasRegionFound, ui.Rect{W: 1400, H: 900})
	}
	clickVisibleWorkspaceTarget(t, tester, desktop, canvasPage, canvasAssetLabel(placedID, "placed.png"), windowBounds)
	if !tester.HasText("Sources") || !tester.HasText("Derived") || !tester.HasText(fmt.Sprintf("archived.png · %d · archived", archivedID)) {
		t.Fatalf("Canvas relationship directions or archived endpoint missing: %q", tester.Texts())
	}
	writeScreenshot(t, "relationship-explorer-canvas", tester.Image())
	requireDesktopPage(t, desktop, canvasPage)
	if _, available := tester.AccessByRole(ui.RoleButton, relationshipActionName(fmt.Sprintf("archived.png · %d · archived", archivedID))); available {
		t.Fatal("archived relationship endpoint is actionable")
	}
	if _, found := desktop.workspace.relations.endpoints[derivedID]; !found {
		t.Fatal("snapshot endpoint index omitted the unplaced derived asset")
	}
	ordered := desktop.workspace.relations.sources[derivedID]
	if len(ordered) != 25 {
		t.Fatalf("relationship snapshot order = %#v", ordered)
	}
	for i := 1; i < len(ordered); i++ {
		if ordered[i-1].PairingOrder >= ordered[i].PairingOrder || ordered[i-1].ID >= ordered[i].ID {
			t.Fatalf("real repository relationships are not in stable unique pairing order at %d: %#v then %#v", i, ordered[i-1], ordered[i])
		}
	}
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("derived.png · %d", derivedID)),
		"Canvas relationships", &desktop.canvasRelScroll, &desktop.assetDetailsScroll, ui.Rect{W: 1400, H: 900})
	if desktop.page != assetsPage || desktop.selectedID != derivedID || !tester.HasText("Placement is unavailable in this native preview.") {
		t.Fatalf("unplaced endpoint navigation: page=%v selected=%d texts=%q", desktop.page, desktop.selectedID, tester.Texts())
	}
	if !tester.HasText(longPrompt) || !tester.HasText("Read-only relationships. This preview cannot edit links or placement.") {
		t.Fatalf("Assets details omit the full prompt body or read-only disclosure: promptBody=%v readOnly=%v",
			tester.HasText(longPrompt), tester.HasText("Read-only relationships. This preview cannot edit links or placement."))
	}
	region, regionFound := tester.AccessByRole(ui.RoleRegion, "Asset details")
	window := windowBounds
	if !regionFound || region.Bounds.W <= 0 || region.Bounds.H <= 0 || !rectContainedBy(region.Bounds, window) ||
		desktop.assetDetailsScroll.MaxY <= 0 || desktop.assetDetailsScroll.Y != 0 {
		t.Fatalf("Assets detail scroll surface is not mounted at its initial position: region=%#v found=%v scroll=%#v",
			region, regionFound, desktop.assetDetailsScroll)
	}
	// Resolve the relationship control by its accessible button name, not the
	// duplicate asset-row label in the left-hand list.
	deepLabel := fmt.Sprintf("source-15.png · %d · missing file", deepSourceID)
	deepAction := relationshipActionName(deepLabel)
	requirePageButton(t, tester, desktop, assetsPage, deepAction)
	beforeButton, beforeFound := tester.Find(deepLabel)
	if !beforeFound || !rectOutside(beforeButton, region.Bounds) {
		t.Fatalf("deep relationship action must start outside the Assets viewport: clippedText=%#v found=%v region=%#v window=%#v",
			beforeButton, beforeFound, region, window)
	}
	if err := tester.Click(deepAction); err == nil {
		t.Fatalf("deep Assets action was hit-testable before scrolling: text=%#v region=%#v selection=%d",
			beforeButton, region, desktop.selectedID)
	}
	pointX, pointY := region.Bounds.X+region.Bounds.W/2, region.Bounds.Y+region.Bounds.H/2
	otherOwnerY := desktop.canvasRelScroll.Y
	initialScrollY := desktop.assetDetailsScroll.Y
	lastScrollY := initialScrollY
	var regionAfter ui.AccessInfo
	var afterButton ui.Rect
	regionAfterFound, afterFound := false, false
	for event := 0; event < 12; event++ {
		tester.Scroll(pointX, pointY, 0, 180)
		tester.Frame()
		regionAfter, regionAfterFound = tester.AccessByRole(ui.RoleRegion, "Asset details")
		afterButton, afterFound = tester.Find(deepLabel)
		if !regionAfterFound || !afterFound || !rectContainedBy(regionAfter.Bounds, window) {
			t.Fatalf("pointer event %d lost the Assets scroll owner or deep action: point=(%.1f,%.1f) owner=%#v found=%v text=%#v found=%v window=%#v scroll=%#v",
				event+1, pointX, pointY, regionAfter, regionAfterFound, afterButton, afterFound, window, desktop.assetDetailsScroll)
		}
		if (afterButton.W <= 0 || afterButton.H <= 0) && !rectOutside(afterButton, regionAfter.Bounds) {
			t.Fatalf("pointer event %d left the clipped Assets target without an outside anchor: target=%#v owner=%#v scroll=%#v",
				event+1, afterButton, regionAfter, desktop.assetDetailsScroll)
		}
		if desktop.assetDetailsScroll.Y <= lastScrollY || desktop.assetDetailsScroll.Y > desktop.assetDetailsScroll.MaxY || desktop.canvasRelScroll.Y != otherOwnerY {
			t.Fatalf("pointer event %d did not advance only the Assets owner: point=(%.1f,%.1f) beforeY=%.1f assets=%#v canvasY=%.1f target=%#v",
				event+1, pointX, pointY, lastScrollY, desktop.assetDetailsScroll, desktop.canvasRelScroll.Y, afterButton)
		}
		lastScrollY = desktop.assetDetailsScroll.Y
		if rectContainedBy(afterButton, regionAfter.Bounds) {
			break
		}
	}
	if !regionAfterFound || !afterFound || !rectContainedBy(afterButton, regionAfter.Bounds) || desktop.assetDetailsScroll.Y <= initialScrollY {
		t.Fatalf("bounded precise pointer scroll did not reveal the deep Assets action: point=(%.1f,%.1f) initial=%#v final=%#v owner=%#v target=%#v window=%#v",
			pointX, pointY, beforeButton, desktop.assetDetailsScroll, regionAfter, afterButton, window)
	}
	coverageBounds, found := tester.Find("Showing 20 of 25 relationships; 5 not shown.")
	if !found || !rectContainedBy(coverageBounds, regionAfter.Bounds) {
		t.Fatalf("relationship truncation notice is not reachable after scrolling: bounds=%#v found=%v", coverageBounds, found)
	}
	clickRelationshipAction(t, tester, desktop, assetsPage, deepLabel)
	if desktop.selectedID != deepSourceID {
		t.Fatalf("hit-tested deep relationship action selected=%d want=%d", desktop.selectedID, deepSourceID)
	}
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("derived.png · %d", derivedID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	if desktop.selectedID != derivedID {
		t.Fatalf("return to derived asset after scrolling check: selected=%d", desktop.selectedID)
	}
	if cachedPreviewFixtureSupported() {
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
		if !hasExpectedPreviewBitmap(desktop.previewPixels) {
			t.Fatal("Assets navigation did not load the real cached preview")
		}
		writeScreenshot(t, "relationship-explorer-assets", tester.Image())
	}
	placedAction := relationshipActionName(fmt.Sprintf("placed.png · %d", placedID))
	placedButton := requirePageButton(t, tester, desktop, assetsPage, placedAction)
	placedFound := true
	placedBounds := placedButton.Bounds
	region, regionFound = tester.AccessByRole(ui.RoleRegion, "Asset details")
	if !placedFound || !regionFound || !rectContainedBy(region.Bounds, window) || desktop.assetDetailsScroll.MaxY <= 0 {
		t.Fatalf("duplicate source traversal is missing its Assets scroll owner or target: owner=%#v found=%v target=%#v found=%v scroll=%#v",
			region, regionFound, placedBounds, placedFound, desktop.assetDetailsScroll)
	}
	lastAssetsY := desktop.assetDetailsScroll.Y
	otherCanvasY := desktop.canvasRelScroll.Y
	for event := 0; event < 12 && !rectContainedBy(placedBounds, region.Bounds); event++ {
		pointX, pointY := region.Bounds.X+region.Bounds.W/2, region.Bounds.Y+region.Bounds.H/2
		deltaY := float32(180)
		if placedBounds.Y < region.Bounds.Y {
			deltaY = -deltaY
		}
		tester.Scroll(pointX, pointY, 0, deltaY)
		tester.Frame()
		region, regionFound = tester.AccessByRole(ui.RoleRegion, "Asset details")
		placedButton, placedFound = tester.AccessByRole(ui.RoleButton, placedAction)
		placedBounds = placedButton.Bounds
		if !regionFound || !placedFound || !rectContainedBy(region.Bounds, window) {
			t.Fatalf("duplicate source scroll event %d lost the Assets owner or target: point=(%.1f,%.1f) owner=%#v found=%v target=%#v found=%v scroll=%#v",
				event+1, pointX, pointY, region, regionFound, placedBounds, placedFound, desktop.assetDetailsScroll)
		}
		if (placedBounds.W <= 0 || placedBounds.H <= 0) && !rectOutside(placedBounds, region.Bounds) {
			t.Fatalf("duplicate source scroll event %d left a clipped target anchor inside its owner: target=%#v owner=%#v scroll=%#v",
				event+1, placedBounds, region, desktop.assetDetailsScroll)
		}
		movedTowardTarget := (deltaY > 0 && desktop.assetDetailsScroll.Y > lastAssetsY) ||
			(deltaY < 0 && desktop.assetDetailsScroll.Y < lastAssetsY)
		if !movedTowardTarget || desktop.assetDetailsScroll.Y < 0 || desktop.assetDetailsScroll.Y > desktop.assetDetailsScroll.MaxY || desktop.canvasRelScroll.Y != otherCanvasY {
			t.Fatalf("duplicate source scroll event %d did not move only the Assets owner: beforeY=%.1f assets=%#v canvasY=%.1f target=%#v",
				event+1, lastAssetsY, desktop.assetDetailsScroll, desktop.canvasRelScroll.Y, placedBounds)
		}
		lastAssetsY = desktop.assetDetailsScroll.Y
	}
	if !rectContainedBy(placedBounds, region.Bounds) {
		t.Fatalf("bounded Assets scrolling did not reveal duplicate source action: owner=%#v target=%#v scroll=%#v",
			region, placedBounds, desktop.assetDetailsScroll)
	}
	clickRelationshipAction(t, tester, desktop, assetsPage, fmt.Sprintf("placed.png · %d", placedID))
	if desktop.selectedID != placedID {
		t.Fatalf("duplicate source endpoint selection = %d, want %d", desktop.selectedID, placedID)
	}
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("derived.png · %d", derivedID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	if desktop.selectedID != derivedID {
		t.Fatalf("duplicate derived endpoint selection = %d, want %d", desktop.selectedID, derivedID)
	}
	if cachedPreviewFixtureSupported() {
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	}
	if !tester.HasText(fmt.Sprintf("missing-source.png · %d · missing file", missingID)) {
		t.Fatalf("missing active source is not inspectable: %q", tester.Texts())
	}
	if !tester.HasText("Showing 20 of 25 relationships; 5 not shown.") || !tester.HasText("Read-only relationships. This preview cannot edit links or placement.") {
		t.Fatalf("scrollable relationship details missing the coverage or read-only notice: %q", tester.Texts())
	}
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("missing-source.png · %d · missing file", missingID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	if desktop.selectedID != missingID || !tester.HasText("The source file is missing from disk.") {
		t.Fatalf("missing active source selection = %d, texts=%q", desktop.selectedID, tester.Texts())
	}
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("derived.png · %d", derivedID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	if desktop.selectedID != derivedID {
		t.Fatalf("return from missing source to its actual derived endpoint: selected=%d want=%d", desktop.selectedID, derivedID)
	}

	// All filter changes below use their mounted selectors and real keyboard input.
	chooseRelationshipFilter(t, tester, desktop, "Asset pairing", ui.KeyDown)
	chooseRelationshipFilter(t, tester, desktop, "Asset tags", ui.KeyDown)
	if desktop.pairingFilter != pairingPaired || desktop.tagFilterKey == 0 || desktop.filterNotice != "" {
		t.Fatalf("compatible filter setup changed selection/notice unexpectedly: pairing=%v tag=%d notice=%q", desktop.pairingFilter, desktop.tagFilterKey, desktop.filterNotice)
	}
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("other-source.png · %d", otherID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	if desktop.selectedID != otherID || desktop.pairingFilter != pairingPaired || desktop.availabilityFilter != availabilityAllActive ||
		desktop.tagFilterKey == 0 || desktop.filterNotice != "" {
		t.Fatalf("compatible filters were not preserved: selection=%d pairing=%v availability=%v tag=%d notice=%q",
			desktop.selectedID, desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, desktop.filterNotice)
	}
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("derived.png · %d", derivedID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	if desktop.selectedID != derivedID || desktop.filterNotice != "" {
		t.Fatalf("compatible return did not retain selection and filters: selected=%d notice=%q", desktop.selectedID, desktop.filterNotice)
	}
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("missing-source.png · %d · missing file", missingID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	if desktop.selectedID != missingID || desktop.pairingFilter != pairingPaired || desktop.availabilityFilter != availabilityAllActive ||
		desktop.tagFilterKey != 0 || !tester.HasText("Cleared incompatible Asset tags filters to show the related asset.") {
		t.Fatalf("tag incompatibility cleared compatible filters incorrectly: selection=%d pairing=%v availability=%v tag=%d texts=%q",
			desktop.selectedID, desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, tester.Texts())
	}
	chooseRelationshipFilter(t, tester, desktop, "Source availability", ui.KeyEnd)
	chooseRelationshipFilter(t, tester, desktop, "Asset tags", ui.KeyDown, ui.KeyDown)
	if desktop.selectedID != missingID || desktop.availabilityFilter != availabilityMissingActive || desktop.tagFilterKey == 0 {
		t.Fatalf("filters compatible with the missing source were not retained: selected=%d availability=%v tag=%d",
			desktop.selectedID, desktop.availabilityFilter, desktop.tagFilterKey)
	}
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("derived.png · %d", derivedID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	if desktop.selectedID != derivedID || desktop.pairingFilter != pairingPaired || desktop.availabilityFilter != availabilityAllActive ||
		desktop.tagFilterKey == 0 || !tester.HasText("Cleared incompatible Source availability filters to show the related asset.") {
		t.Fatalf("availability incompatibility cleared compatible filters incorrectly: selected=%d pairing=%v availability=%v tag=%d texts=%q",
			desktop.selectedID, desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, tester.Texts())
	}
	chooseRelationshipFilter(t, tester, desktop, "Asset pairing", ui.KeyEnd)
	chooseRelationshipFilter(t, tester, desktop, "Source availability", ui.KeyEnd)
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	clickVisibleWorkspaceTarget(t, tester, desktop, canvasPage, canvasAssetLabel(placedID, "placed.png"), windowBounds)
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("derived.png · %d", derivedID)),
		"Canvas relationships", &desktop.canvasRelScroll, &desktop.assetDetailsScroll, window)
	if desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey == 0 ||
		!tester.HasText("Cleared incompatible Pairing, Source availability filters to show the related asset.") {
		t.Fatalf("mixed compatibility was not applied per filter: pairing=%v availability=%v tag=%d texts=%q",
			desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, tester.Texts())
	}
	clickAssetListItem(t, tester, desktop, derivedID, "derived.png")
	if desktop.filterNotice != "" {
		t.Fatalf("ordinary selection did not reset the navigation notice: %q", desktop.filterNotice)
	}
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("missing-source.png · %d · missing file", missingID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	chooseRelationshipFilter(t, tester, desktop, "Source availability", ui.KeyEnd)
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("derived.png · %d", derivedID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	if desktop.filterNotice != "Cleared incompatible Source availability filters to show the related asset." ||
		!tester.HasText(desktop.filterNotice) {
		t.Fatalf("real relationship navigation did not show the incompatible-availability notice: notice=%q text=%q", desktop.filterNotice, tester.Texts())
	}
	chooseRelationshipFilter(t, tester, desktop, "Source availability", ui.KeyEnd)
	if desktop.filterNotice != "" {
		t.Fatalf("ordinary mounted filter change did not reset the real navigation notice: %q", desktop.filterNotice)
	}
	chooseRelationshipFilter(t, tester, desktop, "Source availability", ui.KeyHome)
	chooseRelationshipFilter(t, tester, desktop, "Asset tags", ui.KeyHome)
	if desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 {
		t.Fatalf("mounted filter controls did not restore all active assets and tags: availability=%v tag=%d",
			desktop.availabilityFilter, desktop.tagFilterKey)
	}
	chooseRelationshipFilter(t, tester, desktop, "Asset pairing", ui.KeyEnd)
	if desktop.pairingFilter != pairingUnpaired {
		t.Fatalf("unpaired filter was not applied before selecting the fixture's unpaired asset: pairing=%v", desktop.pairingFilter)
	}
	clickAssetListItem(t, tester, desktop, emptyID, "empty.png")
	if desktop.selectedID != emptyID {
		t.Fatalf("unpaired asset selection = %d, want %d", desktop.selectedID, emptyID)
	}
	texts := tester.Texts()
	noneSections := 0
	for _, text := range texts {
		if text == "None" {
			noneSections++
		}
	}
	if !tester.HasText("Sources") || !tester.HasText("Derived") || noneSections != 2 {
		t.Fatalf("unpaired asset relationship sections are not both empty: None sections=%d texts=%q", noneSections, texts)
	}
	chooseRelationshipFilter(t, tester, desktop, "Asset pairing", ui.KeyHome)
	relatedTagKey := tagFilterKeyForName(t, desktop.tagFilterCatalog, "related")
	chooseRelationshipFilter(t, tester, desktop, "Asset tags", ui.KeyDown, ui.KeyDown)
	if desktop.tagFilterKey != relatedTagKey {
		t.Fatalf("mounted Asset tags control selected key %d, want related tag key %d", desktop.tagFilterKey, relatedTagKey)
	}
	clickVisibleAssetListItem(t, tester, desktop, derivedID, "derived.png", windowBounds)
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("missing-source.png · %d · missing file", missingID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	chooseRelationshipFilter(t, tester, desktop, "Source availability", ui.KeyEnd)
	clickRelationshipActionInScrollRegion(t, tester, desktop, relationshipActionName(fmt.Sprintf("derived.png · %d", derivedID)),
		"Asset details", &desktop.assetDetailsScroll, &desktop.canvasRelScroll, window)
	if desktop.filterNotice != "Cleared incompatible Source availability filters to show the related asset." || !tester.HasText(desktop.filterNotice) {
		t.Fatalf("real relationship navigation did not leave a visible notice before Back: notice=%q text=%q", desktop.filterNotice, tester.Texts())
	}

	if got := observer.dataVersion(t); got != baselineVersion {
		t.Fatalf("relationship UI actions wrote to SQLite after repository open: data_version %d -> %d", baselineVersion, got)
	}
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("relationship traversal removed the existing preview cache: %v", err)
	}
	viewport, err := (&service.ImageService{}).GetViewport(repoPath)
	if err != nil || viewport != nil {
		t.Fatalf("relationship navigation persisted a camera change: viewport=%#v err=%v", viewport, err)
	}
	staleAfterBack := desktop.relationshipNavigationAction()
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("Back to Recent: %v", err)
	}
	if desktop.workspace == nil || desktop.selectedID != derivedID || !desktop.loading {
		t.Fatalf("Back did not retain the current workspace while navigation was pending: workspace=%t selection=%d loading=%v", desktop.workspace != nil, desktop.selectedID, desktop.loading)
	}
	if desktop.filterNotice != "" {
		t.Fatalf("Back retained a relationship navigation notice: %q", desktop.filterNotice)
	}
	staleAfterBack(derivedID)
	if desktop.workspace == nil || desktop.selectedID != derivedID {
		t.Fatalf("mounted relationship action changed state while Back was pending: workspace=%t selection=%d", desktop.workspace != nil, desktop.selectedID)
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	if desktop.workspace != nil || desktop.selectedID != 0 {
		t.Fatalf("successful Back retained workspace selection: workspace=%t selection=%d", desktop.workspace != nil, desktop.selectedID)
	}
	staleAfterBack(derivedID)
	if desktop.workspace != nil || desktop.selectedID != 0 {
		t.Fatalf("mounted relationship action changed state after Back completed: workspace=%t selection=%d", desktop.workspace != nil, desktop.selectedID)
	}
	if got := observer.dataVersion(t); got != baselineVersion {
		t.Fatalf("Back wrote to SQLite after repository open: data_version %d -> %d", baselineVersion, got)
	}
}

func chooseRelationshipFilter(t *testing.T, tester *ui.Tester, desktop *Desktop, label string, keys ...ui.Key) {
	t.Helper()
	requireDesktopPage(t, desktop, assetsPage)
	if err := tester.Click(label); err != nil {
		t.Fatalf("open %s filter: %v; texts=%q", label, err, tester.Texts())
	}
	for _, key := range keys {
		tester.Key(0, key)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
}

func TestRelationshipIndexBoundsRowsAndHandlesMissingDuplicateEndpoints(t *testing.T) {
	canvas := &service.CanvasData{
		Images:        []service.ImageInfo{{ID: 1, FileName: "duplicate.png"}, {ID: 2, FileName: "duplicate.png"}},
		Relationships: make([]service.RelationshipInfo, relationshipPanelLimit+1),
	}
	for i := range canvas.Relationships {
		canvas.Relationships[i] = service.RelationshipInfo{ID: int64(len(canvas.Relationships) - i), SourceImageID: 1, DerivedImageID: 2, PairingOrder: int64(i)}
	}
	index := buildRelationshipIndex(canvas, []service.LibraryRow{{ID: 1}, {ID: 2}})
	workspace := &WorkspaceData{Canvas: canvas, relations: index}
	if len(index.derived[1]) != relationshipPanelLimit+1 || len(index.sources[2]) != relationshipPanelLimit+1 {
		t.Fatal("relationship index lost duplicate endpoint relationships")
	}
	for i := 1; i < len(index.derived[1]); i++ {
		previous, current := index.derived[1][i-1], index.derived[1][i]
		if previous.PairingOrder > current.PairingOrder ||
			(previous.PairingOrder == current.PairingOrder && previous.ID > current.ID) {
			t.Fatalf("relationship index is not deterministic at %d: %#v then %#v", i, previous, current)
		}
	}
	if name, state := relationshipEndpoint(workspace, 99); name != "Missing endpoint" || state != "unavailable" {
		t.Fatalf("missing endpoint status = %q, %q", name, state)
	}
	if name, state := relationshipEndpoint(workspace, 1); name != "duplicate.png" || state != "" {
		t.Fatalf("duplicate endpoint name/id lookup = %q, %q", name, state)
	}

	largeCanvas := &service.CanvasData{Images: make([]service.ImageInfo, relationshipPanelLimit+2), Relationships: make([]service.RelationshipInfo, relationshipPanelLimit+1)}
	largeAssets := make([]service.LibraryRow, len(largeCanvas.Images))
	for i := range largeCanvas.Images {
		id := int64(i + 1)
		largeCanvas.Images[i] = service.ImageInfo{ID: id, FileName: fmt.Sprintf("asset-%02d.png", id), Placed: i == 0}
		largeAssets[i] = service.LibraryRow{ID: id}
		if i == 0 {
			continue
		}
		largeCanvas.Relationships[i-1] = service.RelationshipInfo{ID: int64(i), SourceImageID: 1, DerivedImageID: id, PairingOrder: int64(i)}
	}
	largeWorkspace := &WorkspaceData{
		Repository: repoapp.Repository{Name: "Synthetic graph", Path: "/synthetic"},
		Assets:     largeAssets, Canvas: largeCanvas, Viewport: service.Viewport{Zoom: 1},
	}
	largeWorkspace.relations = buildRelationshipIndex(largeCanvas, largeAssets)
	tester := ui.NewTester(func(c *ui.Context) {
		workspaceView(c, largeWorkspace, canvasPage, 1, "", false, workspaceActions{}, previewPane{})
	}, 1400, 900)
	tester.Frame()
	if !tester.HasText(fmt.Sprintf("Showing %d of %d relationships; 1 not shown.", relationshipPanelLimit, relationshipPanelLimit+1)) ||
		tester.HasText("asset-22.png · 22 · navigation unavailable") {
		t.Fatalf("large relationship panel did not bound rows and report coverage: %q", tester.Texts())
	}
}

func TestRelationshipNavigationRejectsStaleAndUnavailableCallbacks(t *testing.T) {
	data := &WorkspaceData{
		Repository: repoapp.Repository{Path: "/repo-a"},
		Assets:     []service.LibraryRow{{ID: 1}, {ID: 2}},
		Canvas:     &service.CanvasData{Images: []service.ImageInfo{{ID: 1, Placed: true}, {ID: 2}}},
	}
	data.relations = buildRelationshipIndex(data.Canvas, data.Assets)
	desktop := NewDesktop(nil)
	desktop.workspace = data
	desktop.generation = 4
	desktop.selectedID = 1
	action := desktop.relationshipNavigationAction()
	if action == nil {
		t.Fatal("ready workspace did not expose relationship navigation")
	}
	desktop.generation++
	desktop.workspace = &WorkspaceData{
		Repository: repoapp.Repository{Path: "/repo-b"},
		Assets:     []service.LibraryRow{{ID: 2}},
		Canvas:     &service.CanvasData{Images: []service.ImageInfo{{ID: 2}}},
	}
	desktop.workspace.relations = buildRelationshipIndex(desktop.workspace.Canvas, desktop.workspace.Assets)
	action(2)
	if desktop.workspace.Repository.Path != "/repo-b" || desktop.selectedID != 1 || desktop.page != assetsPage {
		t.Fatalf("stale navigation callback changed the replacement workspace: repo=%q selection=%d page=%v",
			desktop.workspace.Repository.Path, desktop.selectedID, desktop.page)
	}
	desktop.selectedID = 2
	selectionGuard := desktop.relationshipNavigationAction()
	desktop.selectedID = 1
	selectionGuard(2)
	if desktop.selectedID != 1 {
		t.Fatalf("navigation callback survived a selected-asset change: selection=%d", desktop.selectedID)
	}
	desktop.selectedID = 2
	pathGuard := desktop.relationshipNavigationAction()
	desktop.workspace.Repository.Path = "/repo-c"
	pathGuard(2)
	if desktop.workspace.Repository.Path != "/repo-c" || desktop.selectedID != 2 {
		t.Fatalf("navigation callback survived a repository path change: repo=%q selection=%d",
			desktop.workspace.Repository.Path, desktop.selectedID)
	}
	desktop.generation++
	desktop.loading = true
	if desktop.relationshipNavigationAction() != nil {
		t.Fatal("loading workspace exposed a relationship navigation action")
	}
	desktop.loading = false
	closedGuard := desktop.relationshipNavigationAction()
	desktop.Close()
	closedGuard(1)
	if desktop.selectedID != 2 {
		t.Fatalf("relationship callback changed selection after Close: %d", desktop.selectedID)
	}
	if desktop.relationshipNavigationAction() != nil {
		t.Fatal("closed workspace exposed a relationship navigation action")
	}
}
