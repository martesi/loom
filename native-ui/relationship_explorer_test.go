package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
	tester := ui.NewTester(desktop.View, float32(1400), float32(900))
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

	fitProjectedCanvas(t, desktop, dispatcher, tester)
	clickCanvasAsset(t, tester, desktop, placedID, "placed.png")
	openRelationshipInspector(t, desktop, dispatcher, tester)
	requireDesktopPage(t, desktop, canvasPage)
	relationshipInspectorScroll(t, tester, windowBounds)
	if !tester.HasText("Sources") || !tester.HasText("Derived") {
		t.Fatalf("Inspector did not mount both relationship directions: %q", tester.Texts())
	}
	ordered := desktop.workspace.relations.sources[derivedID]
	if len(ordered) != 25 {
		t.Fatalf("relationship snapshot order = %#v", ordered)
	}
	for i := 1; i < len(ordered); i++ {
		if ordered[i-1].PairingOrder >= ordered[i].PairingOrder || ordered[i-1].ID >= ordered[i].ID {
			t.Fatalf("real repository relationships are not in stable pairing order at %d", i)
		}
	}
	graph := canvasRelationshipFixtureSnapshot(t, repoPath)
	history := countNativeArrangeHistory(t, repoPath)
	zoom := desktop.workspace.Viewport.Zoom
	goTo := func(label string, id int64, filename string) {
		t.Helper()
		scrollToRelationshipAction(t, desktop, tester, label, windowBounds, false)
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		requireCenteredRelationshipEndpoint(t, desktop, dispatcher, tester, id, filename, zoom)
		awaitInspectorReady(t, desktop, dispatcher, tester)
	}
	goTo("Go to derived asset derived.png", derivedID, "derived.png")
	// The endpoint is unplaced in the database but projected in View; Wails
	// uses the current displayed node before falling back to Assets.
	if prompt, ok := tester.AccessNamed("Prompt text"); !ok || prompt.Value != longPrompt {
		t.Fatal("Inspector lost the related asset's persisted prompt")
	}
	goTo("Go to source asset source-15.png", deepSourceID, "source-15.png")
	goTo("Go to derived asset derived.png", derivedID, "derived.png")
	goTo("Go to source asset placed.png", placedID, "placed.png")
	goTo("Go to derived asset derived.png", derivedID, "derived.png")
	goTo("Go to source asset missing-source.png", missingID, "missing-source.png")
	goTo("Go to derived asset derived.png", derivedID, "derived.png")
	if got := observer.dataVersion(t); got == baselineVersion {
		t.Fatal("the observer did not detect the committed camera navigation")
	}
	baselineVersion = observer.dataVersion(t)
	if !reflect.DeepEqual(graph, canvasRelationshipFixtureSnapshot(t, repoPath)) || countNativeArrangeHistory(t, repoPath) != history {
		t.Fatal("Go changed the persisted graph, layout, or undo history")
	}
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("relationship traversal removed the existing preview cache: %v", err)
	}

	// A registered endpoint can exist in the relationship snapshot before its
	// current mode exposes a node. Keep its real DB/index/catalog records and
	// sample that renderer boundary with no board node for the endpoint.
	desktop.runOnUI(func() {
		desktop.workspace.Canvas.Images = slices.DeleteFunc(slices.Clone(desktop.workspace.Canvas.Images),
			func(image service.ImageInfo) bool { return image.ID == archivedID })
		desktop.workspace.canvasProjection = canvasWorldProjection{}
		// Model the already-selected saved view independently of the query
		// transport so the mounted Go action must also reset its marker.
		desktop.assetSavedViewActionsOnUI().State.selected = "saved-archived"
		desktop.setAssetSearchOnUI("archived.png")
	})
	camera, cameraCommand := desktop.workspace.Viewport, desktop.cameraCommandID
	tester.Frame()
	fallback := "Go to source asset archived.png"
	scrollToRelationshipAction(t, desktop, tester, fallback, windowBounds, false)
	if err := tester.Click(fallback); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	requireDesktopPage(t, desktop, canvasPage)
	if !desktop.drawerOwnsAssetSelectionOnUI() || !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{archivedID}) ||
		desktop.selectedID != derivedID || desktop.assetSearch != "" || desktop.assetStatus != assetStatusAll ||
		desktop.assetViews.selected != defaultAssetSavedViews[0].ID || desktop.workspace.Viewport != camera || desktop.cameraCommandID != cameraCommand {
		t.Fatalf("fallback did not reveal the exact related file without filters or camera motion: owns=%t drawer=%v want=%d canvasID=%d want=%d search=%q status=%v view=%q committed=%+v want=%+v pending=%d",
			desktop.drawerOwnsAssetSelectionOnUI(), desktop.canvasDrawers.assetsSelection, archivedID, desktop.selectedID, derivedID,
			desktop.assetSearch, desktop.assetStatus, desktop.assetViews.selected, desktop.workspace.Viewport, camera, desktop.cameraCommandID)
	}
	if got := observer.dataVersion(t); got != baselineVersion {
		t.Fatalf("Drawer fallback wrote to SQLite: data_version %d -> %d", baselineVersion, got)
	}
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
	tester := ui.NewTester(func() {
		c := ui.Current()
		renderRelationshipPanel(largeWorkspace, 1, workspaceActions{}, c.Theme())
	}, float32(1400), float32(900))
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
