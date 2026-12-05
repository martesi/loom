package nativeui

import (
	"context"
	"database/sql"
	"fmt"
	"image/color"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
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
	for id, tag := range map[int64]int64{emptyID: otherTag, derivedID: relatedTag} {
		if _, err := repo.AddImageTag(id, tag); err != nil {
			_ = repo.Close()
			t.Fatal(err)
		}
	}
	for _, relation := range []struct {
		source, derived int64
		order           int
	}{{placedID, derivedID, 9}, {missingID, derivedID, 2}, {otherID, derivedID, 2}, {placedID, derivedID, 2}, {placedID, archivedID, 4}} {
		if _, err := repo.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id, pairing_order) VALUES (?, ?, ?)`, relation.source, relation.derived, relation.order); err != nil {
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
	if err := tester.Click(filepath.Base(repoPath)); err != nil {
		t.Fatalf("open synthetic repository from Recent: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil {
		t.Fatal("repository did not load")
	}
	observer := openReadOnlyDataVersion(t, filepath.Join(repoPath, ".loom", "db.sqlite"))
	baselineVersion := observer.dataVersion(t)

	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click(fmt.Sprintf("placed.png · %d", placedID)); err != nil {
		t.Fatalf("select placed Canvas asset: %v; texts=%q", err, tester.Texts())
	}
	if !tester.HasText("Sources") || !tester.HasText("Derived") || !tester.HasText(fmt.Sprintf("archived.png · %d · archived", archivedID)) {
		t.Fatalf("Canvas relationship directions or archived endpoint missing: %q", tester.Texts())
	}
	writeScreenshot(t, "relationship-explorer-canvas", tester.Image())
	if _, available := tester.AccessByRole(ui.RoleButton, fmt.Sprintf("archived.png · %d · archived", archivedID)); available {
		t.Fatal("archived relationship endpoint is actionable")
	}
	if _, found := desktop.workspace.relations.endpoints[derivedID]; !found {
		t.Fatal("snapshot endpoint index omitted the unplaced derived asset")
	}
	ordered := desktop.workspace.relations.sources[derivedID]
	if len(ordered) != 4 || ordered[0].PairingOrder != 2 || ordered[1].PairingOrder != 2 || ordered[2].PairingOrder != 2 ||
		ordered[0].ID >= ordered[1].ID || ordered[1].ID >= ordered[2].ID || ordered[3].PairingOrder != 9 {
		t.Fatalf("relationship snapshot order = %#v", ordered)
	}
	if err := tester.Click(fmt.Sprintf("derived.png · %d", derivedID)); err != nil {
		t.Fatalf("navigate to active unplaced endpoint: %v; texts=%q", err, tester.Texts())
	}
	if desktop.page != assetsPage || desktop.selectedID != derivedID || !tester.HasText("Placement is unavailable in this native preview.") {
		t.Fatalf("unplaced endpoint navigation: page=%v selected=%d texts=%q", desktop.page, desktop.selectedID, tester.Texts())
	}
	if runtime.GOOS == "linux" {
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
		if !hasExpectedPreviewBitmap(desktop.previewPixels) {
			t.Fatal("Assets navigation did not load the real cached preview")
		}
		writeScreenshot(t, "relationship-explorer-assets", tester.Image())
	}
	if err := tester.Click(fmt.Sprintf("placed.png · %d", placedID)); err != nil {
		t.Fatalf("traverse a duplicate source endpoint: %v; texts=%q", err, tester.Texts())
	}
	if desktop.selectedID != placedID {
		t.Fatalf("duplicate source endpoint selection = %d, want %d", desktop.selectedID, placedID)
	}
	if err := tester.Click(fmt.Sprintf("derived.png · %d", derivedID)); err != nil {
		t.Fatalf("traverse back through a duplicate derived endpoint: %v; texts=%q", err, tester.Texts())
	}
	if desktop.selectedID != derivedID {
		t.Fatalf("duplicate derived endpoint selection = %d, want %d", desktop.selectedID, derivedID)
	}
	if runtime.GOOS == "linux" {
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	}
	if !tester.HasText(fmt.Sprintf("missing-source.png · %d · missing file", missingID)) {
		t.Fatalf("missing active source is not inspectable: %q", tester.Texts())
	}
	if err := tester.Click(fmt.Sprintf("missing-source.png · %d · missing file", missingID)); err != nil {
		t.Fatalf("navigate to missing active source: %v; texts=%q", err, tester.Texts())
	}
	if desktop.selectedID != missingID || !tester.HasText("The source file is missing from disk.") {
		t.Fatalf("missing active source selection = %d, texts=%q", desktop.selectedID, tester.Texts())
	}

	// Set all three filters through the real desktop actions. The target is
	// excluded by each filter, so endpoint navigation must clear them together.
	if filterKey, ok := desktop.tagFilterCatalog.keyForLabel("other"); ok {
		desktop.tagFilterAction()(filterKey)
	} else {
		t.Fatal("synthetic other tag is absent from the loaded filter catalog")
	}
	desktop.pairingFilterAction()(pairingUnpaired)
	desktop.availabilityFilterAction()(availabilityMissingActive)
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click(fmt.Sprintf("placed.png · %d", placedID)); err != nil {
		t.Fatalf("reselect placed Canvas endpoint: %v; texts=%q", err, tester.Texts())
	}
	if err := tester.Click(fmt.Sprintf("derived.png · %d", derivedID)); err != nil {
		t.Fatalf("navigate with incompatible filters: %v; texts=%q", err, tester.Texts())
	}
	if desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 ||
		desktop.selectedID != derivedID || !tester.HasText("Asset filters were cleared to show the related asset.") {
		t.Fatalf("incompatible filters were not cleared with notice: pairing=%v availability=%v tag=%d selection=%d texts=%q",
			desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, desktop.selectedID, tester.Texts())
	}
	if err := tester.Click(fmt.Sprintf("empty.png · %d", emptyID)); err != nil {
		t.Fatalf("select unpaired asset with no relations: %v; texts=%q", err, tester.Texts())
	}
	if !tester.HasText("Sources") || !tester.HasText("Derived") {
		t.Fatalf("empty relationship sections missing: %q", tester.Texts())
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
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("Back to Recent: %v", err)
	}
	if desktop.workspace != nil || desktop.selectedID != 0 {
		t.Fatalf("Back retained workspace selection: workspace=%t selection=%d", desktop.workspace != nil, desktop.selectedID)
	}
	if got := observer.dataVersion(t); got != baselineVersion {
		t.Fatalf("Back wrote to SQLite after repository open: data_version %d -> %d", baselineVersion, got)
	}
}

type readOnlyDataVersion struct {
	conn *sql.Conn
}

func openReadOnlyDataVersion(t *testing.T, path string) readOnlyDataVersion {
	t.Helper()
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String() + "?mode=ro"
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(context.Background())
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
		_ = db.Close()
	})
	observer := readOnlyDataVersion{conn: conn}
	observer.dataVersion(t)
	return observer
}

func (observer readOnlyDataVersion) dataVersion(t *testing.T) int64 {
	t.Helper()
	var version int64
	if err := observer.conn.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version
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
	desktop.Close()
	if desktop.relationshipNavigationAction() != nil {
		t.Fatal("closed workspace exposed a relationship navigation action")
	}
}
