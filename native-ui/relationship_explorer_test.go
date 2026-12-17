package nativeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	_ "modernc.org/sqlite"

	"loom/internal/repoapp"
	"loom/internal/service"
)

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
