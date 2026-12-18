package nativeui

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

type fixtureFileClipboard struct {
	data     transfer.Data
	onRead   func()
	writeErr error
}

func (c *fixtureFileClipboard) ReadFiles() ([]string, error) {
	if c.onRead != nil {
		c.onRead()
	}
	return filesFromClipboard(c.data)
}

func (c *fixtureFileClipboard) WriteFiles(paths ...string) error {
	if c.writeErr != nil {
		return c.writeErr
	}
	data, err := transfer.FileData(paths...)
	if err == nil {
		c.data = data
	}
	return err
}

func TestNativeClipboardCopiesOriginalsAndPastesFreshMedia(t *testing.T) {
	desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	clipboard := &fixtureFileClipboard{}
	staging := t.TempDir()
	desktop.runOnUI(func() {
		desktop.fileClipboard = clipboard
		desktop.clipboardStageDir = staging
	})
	tester.Frame()
	path, id := fixture.path, fixture.ids["a.png"]
	assets, tags, prompts := &service.ImageService{}, &service.TagService{}, &service.PromptService{}
	if _, err := tags.AddTag(path, id, "original tag"); err != nil {
		t.Fatal(err)
	}
	if _, err := prompts.CreateAndAttachPrompt(path, id, "Title", "original prompt", ""); err != nil {
		t.Fatal(err)
	}
	if err := (&service.SettingsService{}).Set(path, settingsImportModeKey, "move"); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(path, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	clickCanvasAsset(t, tester, desktop, id, "a.png")
	tester.Key(ui.Cmd, ui.KeyC)
	awaitFixtureClipboardWrite(t, dispatcher, tester, clipboard)
	files, err := clipboard.ReadFiles()
	if err != nil || len(files) != 1 || filepath.Base(files[0]) != "a.png" || files[0] == filepath.Join(path, "a.png") {
		t.Fatalf("expected one detached original file: %v (%v)", files, err)
	}
	staged, err := os.ReadFile(files[0])
	if err != nil || !bytes.Equal(staged, original) {
		t.Fatalf("clipboard file differs from the repository original: %v", err)
	}
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	pasted, err := assets.GetImage(path, clipboardDrawerSelection(t, desktop))
	if err != nil || pasted.ID == id || pasted.FilePath == filepath.Join(path, "a.png") || pasted.Placed || pasted.PromptText != "" {
		t.Fatalf("Assets paste did not select a fresh unplaced identity: %+v (%v)", pasted, err)
	}
	pastedBytes, err := os.ReadFile(pasted.FilePath)
	if err != nil || !bytes.Equal(pastedBytes, original) {
		t.Fatalf("pasted media differs from the staged file: %v", err)
	}
	if actual, err := tags.TagsForImage(path, pasted.ID); err != nil || len(actual) != 0 {
		t.Fatalf("paste inherited original tags: %+v (%v)", actual, err)
	}
	if b, err := os.ReadFile(files[0]); err != nil || !bytes.Equal(b, original) {
		t.Fatalf("paste moved its clipboard source despite the Move picker setting: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(path, "a.png")); err != nil || !bytes.Equal(b, original) {
		t.Fatalf("the original repository file changed: %v", err)
	}

	external := filepath.Join(t.TempDir(), "New media.png")
	if err := os.WriteFile(external, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clipboard.WriteFiles(external); err != nil {
		t.Fatal(err)
	}
	clickDrawerPaletteControl(t, tester, "Collapse Assets shelf")
	clickCanvasAsset(t, tester, desktop, id, "a.png")
	bounds := committedCanvasBounds(t, tester)
	view := desktop.workspace.Viewport
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	placed, err := assets.GetImage(path, desktop.selectedID)
	if err != nil || !placed.Placed || placed.FileName != filepath.Base(external) ||
		placed.CanvasX != (float64(bounds.W)/2-view.X)/view.Zoom ||
		placed.CanvasY != (float64(bounds.H)/2-view.Y)/view.Zoom {
		t.Fatalf("editable Canvas paste missed the visible center: %+v (%v)", placed, err)
	}
	if b, err := os.ReadFile(external); err != nil || !bytes.Equal(b, original) {
		t.Fatalf("Canvas paste changed the external source: %v", err)
	}

	// A Windows Cut offer is rejected before import starts.
	data, err := transfer.FileData(external)
	if err != nil {
		t.Fatal(err)
	}
	clipboard.data = transfer.New(append(data.Items(), transfer.NewItem(
		transfer.Bytes(windowsDropEffect, []byte{2, 0, 0, 0})))...)
	selected := desktop.selectedID
	tester.Key(ui.Cmd, ui.KeyV)
	tester.Frame()
	if !slices.Contains(tester.Texts(), errClipboardCut.Error()) || desktop.loading || desktop.selectedID != selected {
		t.Fatalf("Cut did not have a non-destructive error: %q", tester.Texts())
	}
	assertUnifiedActionFailure(t, desktop, tester, "Couldn’t paste files", errClipboardCut.Error())
	if _, err := clipboard.ReadFiles(); !errors.Is(err, errClipboardCut) {
		t.Fatalf("Cut clipboard envelope: %v", err)
	}
	if b, err := os.ReadFile(external); err != nil || !bytes.Equal(b, original) {
		t.Fatalf("rejecting Cut changed its original: %v", err)
	}
}

func TestAssetsMenuRegularCopyFailureUsesUnifiedNotice(t *testing.T) {
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	isolateConfigDir(t)
	path, images := seedAssetSortAssets(t)
	d, dispatch, tester := openPreviewWindowMedia(t, path)
	clipboard := &fixtureFileClipboard{writeErr: errors.New("fixture clipboard rejected copy")}
	d.runOnUI(func() {
		d.fileClipboard = clipboard
		d.clipboardStageDir = t.TempDir()
	})
	tester.Resize(1240, 900)
	tester.Frame()
	clickNativeBatchTrashControl(t, tester, "Assets")
	copyFile := func(name string) {
		t.Helper()
		if err := tester.RightClick(assetListItemLabel(images[name].ID, name)); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		if err := tester.Focus("Copy"); err != nil {
			t.Fatal(err)
		}
		// Enter copies files; Right opens the separate Copy as Path action.
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
		awaitRepositoryPhase(t, dispatch, func() bool { return d.clipboardCopyPending }, func() { tester.Frame() }, "regular Copy")
	}
	copyFile("tie-a.png")
	assertUnifiedActionFailure(t, d, tester, clipboardCopyFailureTitle, "Could not copy the selected files.")
	tester.Resize(680, 480)
	tester.Frame()
	assertUnifiedActionFailure(t, d, tester, clipboardCopyFailureTitle, "Could not copy the selected files.")
	tester.Resize(1240, 900)
	tester.Frame()
	clipboard.writeErr = nil
	copyFile("tie-b.png")
	assertUnifiedActionFailure(t, d, tester, clipboardCopyFailureTitle, "Could not copy the selected files.")
	copyFile("tie-a.png")
	if d.revealNotice.Peek().visible() {
		t.Fatal("successful retry left the matching Copy failure")
	}
	clipboard.writeErr = errors.New("fixture clipboard rejected copy again")
	copyFile("tie-a.png")
	clickNativeBatchTrashControl(t, tester, "Dismiss notification")
	if d.revealNotice.Peek().visible() {
		t.Fatal("Dismiss did not clear regular Copy notice")
	}
}

func assertUnifiedActionFailure(t *testing.T, d *Desktop, tester *ui.Tester, title, reason string) {
	t.Helper()
	tester.Advance(250 * time.Millisecond)
	alert, ok := tester.AccessByRole(ui.RoleAlert, title)
	if !ok || alert.Description != reason || d.errorText != "" {
		t.Fatalf("expected unified alert %q (%q), got %+v; inline=%q", title, reason, alert, d.errorText)
	}
}

func TestNativeEditPasteReportsImportedButNotPlaced(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Edit paste outside layout bounds", chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "existing", Width: 110, Height: 90},
	}}, nativeArrangeFixtureOptions{})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	// A finite saved camera can be beyond the layout solver’s supported
	// staging range. Import a real asset, then let staging fail.
	if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{X: 1e16, Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800)
	clipboard := &fixtureFileClipboard{}
	path := filepath.Join(t.TempDir(), "imported-without-placement.png")
	writePNG(t, path, color.RGBA{G: 235, A: 255})
	if err := clipboard.WriteFiles(path); err != nil {
		t.Fatal(err)
	}
	d.runOnUI(func() { d.fileClipboard = clipboard })
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["existing.png"], "existing.png"))
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()
	assertUnifiedActionFailure(t, d, tester, "Couldn’t place imported files",
		"Files were imported but not placed on Canvas. Find them in Assets.")
	row := rowForName(d.workspace.Assets, filepath.Base(path))
	if row.ID == 0 || row.Placed || d.workspace.canvasEditPoses[row.ID].staged ||
		!tester.HasText(filepath.Base(path)) {
		t.Fatalf("committed paste is not available as an unplaced asset: %+v", row)
	}
	if bytes, err := os.ReadFile(row.FilePath); err != nil || len(bytes) == 0 {
		t.Fatalf("committed paste is missing from disk: %v", err)
	}
}

func TestNativeSavedEditStagesAssetsPasteAndKeepsDisplayedGeometry(t *testing.T) {
	checkRealPixels := os.Getenv("LOOM_TEST_COLD_PNG") == "1"
	if checkRealPixels {
		requireColdPNGEncoder(t)
	}
	fixture := seedNativeArrangeFixture(t, "Saved Edit with loose asset", chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "upper", Width: 110, Height: 90}, {ID: "lower", Width: 165, Height: 120},
	}}, nativeArrangeFixtureOptions{orphanIDs: []string{"loose"}, unplacedIDs: map[string]bool{"loose": true}})
	images := &service.ImageService{}
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := images.SetViewport(fixture.path, service.Viewport{X: 170, Y: 120, Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	upperX, upperY, upperW, upperH := 335.0, 185.0, 110.0, 90.0
	lowerX, lowerY, lowerW, lowerH := 360.0, 345.0, 165.0, 120.0
	if err := images.SetGeometry(fixture.path, []service.GeometryUpdate{
		{ImageID: fixture.ids["upper.png"], X: &upperX, Y: &upperY, W: &upperW, H: &upperH},
		{ImageID: fixture.ids["lower.png"], X: &lowerX, Y: &lowerY, W: &lowerW, H: &lowerH},
	}); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800)
	oldID := fixture.ids["loose.png"]
	before := nativeCanvasCardBounds(t, tester, findCanvasImage(t, desktop.workspace.Canvas, oldID))

	clipboard := &fixtureFileClipboard{}
	newFile := filepath.Join(t.TempDir(), "new.png")
	writePNG(t, newFile, color.RGBA{G: 235, A: 255})
	if err := clipboard.WriteFiles(newFile); err != nil {
		t.Fatal(err)
	}
	desktop.runOnUI(func() { desktop.fileClipboard = clipboard })
	openCatalogDrawer(t, tester)
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	newID := clipboardDrawerSelection(t, desktop)
	if newID == oldID {
		t.Fatal("Assets paste did not select the new image")
	}
	clickDrawerPaletteControl(t, tester, "Collapse Assets shelf")
	old := findCanvasImage(t, desktop.workspace.Canvas, oldID)
	pasted := findCanvasImage(t, desktop.workspace.Canvas, newID)
	newBounds := nativeCanvasCardBounds(t, tester, pasted)
	// The Wails packing sweep chooses the free space above the upper card.
	want := ui.Rect{X: 525, Y: 135, W: 150, H: 110}
	if nativeCanvasCardBounds(t, tester, old) != before || old.Placed || pasted.Placed || newBounds != want {
		t.Fatalf("restored or staged pose changed: old=%+v pasted=%+v, want pasted=%+v", before, newBounds, want)
	}
	checkStagedPNG := func() {
		t.Helper()
		item := findCanvasImage(t, desktop.workspace.Canvas, newID)
		if bounds := nativeCanvasCardBounds(t, tester, item); bounds != want || item.Placed {
			t.Fatalf("Assets-pasted image lost its transient position: placed=%t bounds=%+v; want %+v", item.Placed, bounds, want)
		}
		if !checkRealPixels {
			return
		}
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
			drainQueuedUpdates(dispatcher)
			tester.Frame()
			if canvasPosterHasFixturePixels(tester.Image(), want) {
				return
			}
		}
		t.Fatal("the registered clipboard PNG did not paint any real pixels")
	}
	checkStagedPNG()
	tester.ClickAt(ui.Point{X: before.X + before.W*0.75, Y: before.Y + before.H*0.75})
	tester.Frame()
	if desktop.selectedID != oldID {
		t.Fatalf("new paste covered the restored selection: selected=%d want=%d", desktop.selectedID, oldID)
	}

	canvasFile := filepath.Join(t.TempDir(), "inside.png")
	writePNG(t, canvasFile, color.RGBA{B: 235, A: 255})
	if err := clipboard.WriteFiles(canvasFile); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	placed := findCanvasImage(t, desktop.workspace.Canvas, desktop.selectedID)
	if placed.FileName != filepath.Base(canvasFile) || !placed.Placed || placed.CanvasX != 430 || placed.CanvasY != 280 {
		t.Fatalf("Canvas-focused paste did not save the expected center: %+v", placed)
	}
	checkStagedPNG()

	beforeRescan := desktop.workspace
	runWorkspaceCommand(t, desktop, tester, "rescan-repository")
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	if desktop.workspace == beforeRescan || desktop.paletteRescanError != "" {
		t.Fatalf("Rescan did not refresh the workspace: %s", desktop.paletteRescanError)
	}
	checkStagedPNG()

	geometry := func() []service.GeometryUpdate {
		t.Helper()
		rows, err := images.GetGeometry(fixture.path, []int64{oldID, newID})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	mounted := desktop.workspace
	var boxes []chronolayout.Box
	for _, box := range mounted.canvasWorldBoxes("edit", workspaceCanvasLayoutWidth(mounted, 1200), workspaceCanvasGroupSpacing(mounted)) {
		boxes = append(boxes, box.layout)
	}
	fit, err := fitViewportForBoxes(boxes, 1200, 800)
	if err != nil {
		t.Fatal(err)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	runWorkspaceCommand(t, desktop, tester, "fit-all")
	awaitCameraStatus(t, desktop, dispatcher, tester, "Camera saved.")
	actualFit, err := images.GetViewport(fixture.path)
	if err != nil || actualFit == nil || *actualFit != fit {
		t.Fatalf("Fit All: got %+v, want staged bounds %+v; %v", actualFit, fit, err)
	}
	for _, row := range geometry() {
		if row.X != nil || row.Y != nil {
			t.Fatal("Paste or Fit wrote a temporary Edit position")
		}
	}
	runWorkspaceCommand(t, desktop, tester, "auto-arrange-active")
	awaitCanvasEdit(t, desktop, dispatcher, tester, "Arrange complete.")
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("Arrange did not make one history entry")
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, desktop, dispatcher, tester, "Undo complete.")
	rows := geometry()
	if rows[0].X == nil || rows[0].Y == nil || *rows[0].X != 0 || *rows[0].Y != 0 ||
		rows[1].X == nil || rows[1].Y == nil || *rows[1].X != 355 || *rows[1].Y != 15 {
		t.Fatalf("Undo did not restore the displayed loose and pasted poses: %+v", rows)
	}
}

func TestNativeClipboardPasteRejectsAStaleSurface(t *testing.T) {
	desktop, _, tester, fixture := openCanvasPointerFixture(t)
	clipboard := &fixtureFileClipboard{}
	external := filepath.Join(t.TempDir(), "Do not import.png")
	original, err := os.ReadFile(filepath.Join(fixture.path, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(external, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clipboard.WriteFiles(external); err != nil {
		t.Fatal(err)
	}
	clickDrawerPaletteControl(t, tester, "Assets")
	// The open shelf overlays the cards at the left. Defocus it through
	// the unobstructed Canvas, not through an underlay card.
	tester.ClickAt(ui.Point{X: 950, Y: 400})
	tester.Frame()
	if desktop.drawerOwnsAssetSelectionOnUI() {
		t.Fatal("the Canvas did not claim the original Paste")
	}
	var read bool
	clipboard.onRead = func() {
		read = true
		// A platform read can pump an event that selects a mounted drawer row.
		desktop.runOnUI(func() {
			id := fixture.ids["b.png"]
			desktop.setDrawerAssetSelectionOnUI([]int64{id}, id)
		})
	}
	desktop.runOnUI(func() { desktop.fileClipboard = clipboard })
	tester.Frame()
	loadGeneration := desktop.generation
	tester.Key(ui.Cmd, ui.KeyV)
	tester.Frame()
	if !read || desktop.page != canvasPage || !desktop.drawerOwnsAssetSelectionOnUI() || desktop.loading || desktop.generation != loadGeneration {
		t.Fatalf("paste did not respect the reentrant surface change: read=%v active=%v loading=%v",
			read, desktop.drawerOwnsAssetSelectionOnUI(), desktop.loading)
	}
	if _, err := os.Stat(filepath.Join(fixture.path, filepath.Base(external))); !os.IsNotExist(err) {
		t.Fatalf("stale paste left an imported file: %v", err)
	}
}

func TestNativeClipboardCloseDiscardsUndeliveredStage(t *testing.T) {
	desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	clipboard := &fixtureFileClipboard{}
	staging := t.TempDir()
	desktop.runOnUI(func() {
		desktop.fileClipboard = clipboard
		desktop.clipboardStageDir = staging
	})
	tester.Frame()
	clickCanvasAsset(t, tester, desktop, fixture.ids["a.png"], "a.png")
	tester.Key(ui.Cmd, ui.KeyC)
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	done := make(chan struct{})
	go func() {
		desktop.noOwnerWork.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-timer.C:
		t.Fatal("copy did not finish staging")
	}
	entries, err := os.ReadDir(staging)
	if err != nil || len(entries) != 1 || len(dispatcher.updates) == 0 || len(clipboard.data.Formats()) != 0 {
		t.Fatalf("expected detached files and an undelivered clipboard callback: %v (%v)", entries, err)
	}
	closeDesktopAndWait(t, desktop)
	if entries, err := os.ReadDir(staging); err != nil || len(entries) != 0 {
		t.Fatalf("closing without delivering the callback leaked staged files: %v (%v)", entries, err)
	}
	for len(dispatcher.updates) != 0 {
		(<-dispatcher.updates)()
	}
	if len(clipboard.data.Formats()) != 0 {
		t.Fatal("stale callback wrote to the clipboard after Close")
	}
}

func TestNativeClipboardCopiesFolderAssetAndRevealsRootPaste(t *testing.T) {
	desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	album := filepath.Join(fixture.path, "Album")
	if err := os.Mkdir(album, 0o755); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(fixture.path, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	const sibling = "Album photo.png"
	if err := os.WriteFile(filepath.Join(album, sibling), original, 0o600); err != nil {
		t.Fatal(err)
	}
	const name = "Clipboard photo.png"
	source := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(source, original, 0o600); err != nil {
		t.Fatal(err)
	}
	clipboard := &fixtureFileClipboard{}
	staging := t.TempDir()
	desktop.runOnUI(func() {
		desktop.fileClipboard = clipboard
		desktop.clipboardStageDir = staging
	})
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	awaitText := func(label string) {
		t.Helper()
		timer := time.NewTimer(4 * time.Second)
		defer timer.Stop()
		for !slices.Contains(tester.Texts(), label) {
			select {
			case update := <-dispatcher.updates:
				update()
				tester.Frame()
			case <-timer.C:
				t.Fatalf("folder did not show %q: %q", label, tester.Texts())
			}
		}
	}
	tester.Frame()
	click("Assets")
	click("Folders")
	awaitText("Folder: Album")
	click("Folder: Album")
	awaitText(sibling)
	if desktop.assetFolder == nil || desktop.assetFolder.path != "Album" || len(desktop.assetFolder.rows) != 1 {
		t.Fatal("fixture did not mount the album")
	}
	folderAsset := desktop.assetFolder.rows[0]
	if _, found := lightboxAsset(desktop.workspace, folderAsset.ID); found {
		t.Fatal("fixture asset must be discovered only by the mounted folder")
	}
	click(assetListItemLabel(folderAsset.ID, sibling))
	tester.Key(ui.Cmd, ui.KeyC)
	awaitFixtureClipboardWrite(t, dispatcher, tester, clipboard)
	files, err := clipboard.ReadFiles()
	if err != nil || len(files) != 1 || filepath.Base(files[0]) != sibling || files[0] == folderAsset.FilePath {
		t.Fatalf("folder-only selection did not produce a detached clipboard file: %v (%v)", files, err)
	}
	if copied, err := os.ReadFile(files[0]); err != nil || !bytes.Equal(copied, original) {
		t.Fatalf("detached folder copy does not contain the original bytes: %v", err)
	}

	ignored := filepath.Join(t.TempDir(), "Not media.txt")
	if err := os.WriteFile(ignored, []byte("not media"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clipboard.WriteFiles(ignored); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.assetFolder == nil || desktop.assetFolder.path != "Album" || !slices.Contains(tester.Texts(), sibling) {
		t.Fatalf("rejected paste changed the mounted folder: %q", tester.Texts())
	}
	assertUnifiedActionFailure(t, desktop, tester, "Couldn’t import media", "Check the selected files and try again.")
	if err := clipboard.WriteFiles(source); err != nil {
		t.Fatal(err)
	}
	// Wails imports into the repository and reveals the result in All Assets;
	// the mounted navigator folder is not an import destination.
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	imported, err := (&service.ImageService{}).GetImage(fixture.path, clipboardDrawerSelection(t, desktop))
	if err != nil || filepath.Clean(imported.FilePath) != filepath.Join(fixture.path, name) || imported.Placed {
		t.Fatalf("folder paste did not select a new root-level import: %+v (%v)", imported, err)
	}
	row, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(imported.ID, name))
	if desktop.assetFolder != nil || !found || !row.Checked {
		t.Fatalf("pasted asset was not revealed and selected in All Assets: %+v (%v)", row, found)
	}
	if _, err := os.Stat(filepath.Join(album, name)); !os.IsNotExist(err) {
		t.Fatalf("paste wrote to the mounted folder: %v", err)
	}
	for _, path := range []string{source, filepath.Join(album, sibling), imported.FilePath} {
		if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, original) {
			t.Fatalf("clipboard paste did not preserve fixture bytes: %v", err)
		}
	}
}

func clickClipboardAsset(t *testing.T, d *Desktop, tester *ui.Tester, id int64, name string) {
	t.Helper()
	action := assetListItemLabel(id, name)
	requirePageButton(t, tester, d, canvasPage, action)
	clickDrawerPaletteControl(t, tester, action)
	if !d.drawerOwnsAssetSelectionOnUI() || !slices.Contains(d.canvasDrawers.assetsSelection, id) {
		t.Fatalf("mounted Assets did not select %q: %v", action, d.canvasDrawers.assetsSelection)
	}
}

func clipboardDrawerSelection(t *testing.T, d *Desktop) int64 {
	t.Helper()
	if d.page != canvasPage || !d.drawerOwnsAssetSelectionOnUI() || len(d.canvasDrawers.assetsSelection) != 1 {
		t.Fatalf("expected one mounted Assets target, got page=%v active=%v selection=%v", d.page, d.drawerOwnsAssetSelectionOnUI(), d.canvasDrawers.assetsSelection)
	}
	return d.canvasDrawers.assetsSelection[0]
}

func awaitFixtureClipboardWrite(t *testing.T, dispatcher *queuedDispatcher, tester *ui.Tester, clipboard *fixtureFileClipboard) {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for len(clipboard.data.Formats()) == 0 {
		select {
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case <-timer.C:
			t.Fatalf("native file list was not written: %q", tester.Texts())
		}
	}
}

func TestNativeClipboardPasteYieldsToReentrantAssetOwners(t *testing.T) {
	for _, owner := range []string{"Inspector", "Trash confirmation", "Trash command", "Rescan"} {
		t.Run(owner, func(t *testing.T) {
			desktop, _, tester, fixture := openCanvasPointerFixture(t)
			source := filepath.Join(t.TempDir(), "Do not import.png")
			original, err := os.ReadFile(filepath.Join(fixture.path, "b.png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(source, original, 0o600); err != nil {
				t.Fatal(err)
			}
			clipboard := &fixtureFileClipboard{}
			if err := clipboard.WriteFiles(source); err != nil {
				t.Fatal(err)
			}
			if err := tester.Click("Assets"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			clickClipboardAsset(t, desktop, tester, fixture.ids["a.png"], "a.png")
			var entered bool
			clipboard.onRead = func() {
				// Native reads may pump an event that claims the workspace.
				desktop.runOnUI(func() {
					switch owner {
					case "Inspector":
						desktop.openInspectorOnUI(desktop.inspectorScopeOnUI(), "")
						entered = desktop.inspector != nil
					case "Trash confirmation":
						if request := desktop.drawerAssetLifecycleRequestOnUI(trashAssetsAction); request != nil {
							desktop.startTrashRequestOnUI(request)
						}
						entered = desktop.trashConfirmation != nil
					case "Rescan":
						desktop.paletteRescan = func(ctx context.Context, _ string) (int, error) {
							<-ctx.Done()
							return 0, ctx.Err()
						}
						desktop.startPaletteRescanOnUI("rescan-repository")
						entered = desktop.paletteRescanPending && desktop.paletteRescanCommandID != 0
					case "Trash command":
						if request := desktop.drawerAssetLifecycleRequestOnUI(trashAssetsAction); request != nil {
							desktop.startTrashRequestOnUI(request)
						}
						if confirm := desktop.trashConfirmation; confirm != nil {
							desktop.trashConfirmation = nil
							desktop.submitAssetLifecycleOnUI(confirm.request)
						}
						entered = desktop.assetLifecycleCommandID != 0 && desktop.trashConfirmation == nil
					}
				})
			}
			desktop.runOnUI(func() { desktop.fileClipboard = clipboard })
			tester.Frame()
			generation := desktop.generation
			tester.Key(ui.Cmd, ui.KeyV)
			tester.Frame()
			if !entered || desktop.loading || desktop.generation != generation {
				t.Fatalf("paste did not yield to %s: owner=%t loading=%t", owner, entered, desktop.loading)
			}
			if owner == "Rescan" && (!desktop.paletteRescanPending || desktop.paletteRescanCommandID == 0) {
				t.Fatal("paste canceled a rescan already admitted by the owner")
			}
			if _, err := os.Stat(filepath.Join(fixture.path, filepath.Base(source))); !os.IsNotExist(err) {
				t.Fatalf("paste wrote a file while %s owned the workspace: %v", owner, err)
			}
		})
	}
}

func TestNativeClipboardImportDoesNotRunRepositoryMaintenance(t *testing.T) {
	desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	path := fixture.path
	images := &service.ImageService{}
	original, err := os.ReadFile(filepath.Join(path, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "Selected media.png")
	unselected := filepath.Join(path, "Unselected media.png")
	for _, file := range []string{source, unselected} {
		if err := os.WriteFile(file, original, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Age Trash only after the initial workspace has opened.
	trashedID := fixture.ids["b.png"]
	if err := images.TrashImage(path, trashedID); err != nil {
		t.Fatal(err)
	}
	trashed, err := images.GetImage(path, trashedID)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.DB.Exec("UPDATE images SET trashed_at = '2000-01-01T00:00:00.000Z' WHERE id = ?", trashedID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec("UPDATE images SET width = 0, height = 0 WHERE id = ?", fixture.ids["c.png"]); err != nil {
		t.Fatal(err)
	}
	view := service.Viewport{X: 39, Y: 24, Zoom: 1.3}
	if err := images.SetViewport(path, view); err != nil {
		t.Fatal(err)
	}
	clipboard := &fixtureFileClipboard{}
	if err := clipboard.WriteFiles(source); err != nil {
		t.Fatal(err)
	}
	desktop.runOnUI(func() { desktop.fileClipboard = clipboard })
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()

	imported, err := images.GetImage(path, desktop.selectedID)
	if err != nil || imported.FilePath != filepath.Join(path, filepath.Base(source)) || !imported.Placed {
		t.Fatalf("clipboard import was not selected and placed: %+v (%v)", imported, err)
	}
	if desktop.workspace.Viewport != view || !desktop.workspace.ViewportSaved {
		t.Fatalf("import lost the saved camera: %+v", desktop.workspace.Viewport)
	}
	layout := desktop.workspace.Canvas.Layout
	persisted, err := images.GetLayoutSnapshot(path)
	if err != nil || layout.Revision != persisted.Revision || !slices.EqualFunc(layout.Images, persisted.Images, func(a, b service.LayoutImage) bool {
		return a.ID == b.ID
	}) {
		t.Fatalf("import did not install the authoritative layout: %+v (%v)", layout, err)
	}

	if _, err := os.Stat(trashed.FilePath); err != nil {
		t.Fatalf("import removed the expired Trash file: %v", err)
	}
	stillTrashed, err := images.GetImage(path, trashedID)
	if err != nil || !stillTrashed.Trashed || !slices.ContainsFunc(desktop.workspace.TrashedAssets, func(row service.LibraryRow) bool { return row.ID == trashedID }) {
		t.Fatalf("import removed the expired Trash row: %+v (%v)", stillTrashed, err)
	}
	var count int
	if err := repo.DB.QueryRow("SELECT count(*) FROM images WHERE file_path = ?", unselected).Scan(&count); err != nil || count != 0 {
		t.Fatalf("import registered an unselected file: count=%d (%v)", count, err)
	}
	unprobed, err := images.GetImage(path, fixture.ids["c.png"])
	if err != nil || unprobed.Width != 0 || unprobed.Height != 0 {
		t.Fatalf("import repaired unrelated image dimensions: %+v (%v)", unprobed, err)
	}
}
