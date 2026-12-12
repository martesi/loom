package nativeui

import (
	"bytes"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestNativeArchiveCommandsPreserveMixedCanvasGeometry(t *testing.T) {
	for _, test := range []struct {
		action, label string
		archived      bool
	}{
		{"archive-selection", "Archive", true},
		{"unarchive-selection", "Unarchive", false},
	} {
		t.Run(test.label, func(t *testing.T) {
			fixture := seedNativeArchiveFixture(t)
			api := &service.ImageService{}
			if err := api.SetArchived(fixture.path, fixture.ids["b.png"], true); err != nil {
				t.Fatal(err)
			}
			d, dispatch, window := openNativeArrangeJourney(t, fixture.path, 1440, 960)
			before, err := api.GetLayoutSnapshot(fixture.path)
			if err != nil {
				t.Fatal(err)
			}
			camera := d.workspace.Viewport
			a := canvasPointerCard(t, window, fixture, "a.png", false)
			b := canvasPointerCard(t, window, fixture, "b.png", false)
			window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
			testerClickAtWith(window, ui.Shift, ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			assertNativeCardSelection(t, window, fixture)
			launchArchivePaletteAction(t, d, dispatch, window, test.action, test.label)

			assertNativeCardSelection(t, window, fixture)
			for _, card := range []string{"a.png", "b.png"} {
				if archived, found := d.paletteFindAsset(fixture.ids[card]); !found || archived != test.archived {
					t.Fatalf("asset %s did not move to the expected catalog: archived=%t found=%t", card, archived, found)
				}
			}
			if d.workspace.Viewport != camera {
				t.Fatalf("archive changed live camera: got %+v, want %+v", d.workspace.Viewport, camera)
			}
			after, err := api.GetLayoutSnapshot(fixture.path)
			if err != nil || !reflect.DeepEqual(after, before) {
				t.Fatalf("archive changed positions, sizes or topology: before=%+v after=%+v err=%v", before, after, err)
			}
			reopened, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
			for _, card := range []string{"a.png", "b.png"} {
				canvasPointerCard(t, tester, fixture, card, false)
				if archived, found := reopened.paletteFindAsset(fixture.ids[card]); !found || archived != test.archived {
					t.Fatalf("archive not persisted on reopen for %s: archived=%t found=%t", card, archived, found)
				}
			}

			// The opposite-state member was not given a second history entry.
			if result, err := (&service.UndoService{}).Undo(fixture.path); err != nil || result == nil || !result.Applied {
				t.Fatalf("undo archive: result=%+v err=%v", result, err)
			}
			for _, card := range []struct {
				name string
				want bool
			}{{"a.png", false}, {"b.png", true}} {
				rows, err := service.ListImagesContext(t.Context(), fixture.path, service.LibraryQuery{Status: "archived"})
				if err != nil {
					t.Fatal(err)
				}
				if got := rowForName(rows, card.name).ID != 0; got != card.want {
					t.Fatalf("single undo did not restore mixed state: %s archived=%t want=%t", card.name, got, card.want)
				}
			}
		})
	}
}

func TestNativeUnarchiveFromAssetsClearsHiddenSelection(t *testing.T) {
	fixture := seedNativeArchiveFixture(t)
	id := fixture.ids["b.png"]
	if err := (&service.ImageService{}).SetArchived(fixture.path, id, true); err != nil {
		t.Fatal(err)
	}
	d, dispatch, window := openArchivedAssetBrowser(t, fixture.path)
	openCatalogFilters(t, window)
	chooseAssetStatusWithKeyboard(t, window, assetStatusArchived)
	clickDrawerPaletteControl(t, window, assetListItemLabel(id, "b.png"))
	launchArchivePaletteAction(t, d, dispatch, window, "unarchive-selection", "Unarchive")
	if d.assetStatus != assetStatusArchived || len(d.canvasDrawers.assetsSelection) != 0 || len(d.workspace.ArchivedAssets) != 0 ||
		rowForName(d.workspace.Assets, "b.png").ID != id {
		t.Fatalf("unarchive did not update Assets and selection: mode=%v ids=%v rows=%v", d.assetStatus, d.canvasDrawers.assetsSelection, d.workspace.ArchivedAssets)
	}
}

func TestNativeArchiveRefreshDoesNotPurgeOrDiscover(t *testing.T) {
	fixture := seedNativeArchiveFixture(t)
	api := &service.ImageService{}
	trashedID := fixture.ids["b.png"]
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	seedPersistedArchiveTrash(t, repo, trashedID)
	d, dispatch, window := openNativeArrangeJourney(t, fixture.path, 1440, 960)

	// Age the unrelated trash only after initial discovery has completed.
	const old = "2000-01-01T00:00:00.000Z"
	if _, err := repo.DB.Exec("UPDATE images SET trashed_at = ? WHERE id = ?", old, trashedID); err != nil {
		t.Fatal(err)
	}
	trashed, err := repo.GetImageByID(trashedID)
	if err != nil || !trashed.Trashed {
		t.Fatalf("invalid trash fixture: trashed=%t err=%v", trashed.Trashed, err)
	}
	oldBytes, err := os.ReadFile(trashed.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	history, err := repo.PeekUndo()
	if err != nil || history == nil {
		t.Fatalf("missing trash history: %+v %v", history, err)
	}
	before, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(fixture.path, "not-discovered.png"), color.RGBA{R: 92, G: 30, B: 150, A: 255})

	card := canvasPointerCard(t, window, fixture, "a.png", false)
	window.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	launchArchivePaletteAction(t, d, dispatch, window, "archive-selection", "Archive")

	saved, err := repo.GetImageByID(trashedID)
	if err != nil || !reflect.DeepEqual(saved, trashed) {
		t.Fatalf("archive refresh changed unrelated trash row: before=%+v after=%+v err=%v", trashed, saved, err)
	}
	if got, err := os.ReadFile(saved.FilePath); err != nil || !bytes.Equal(got, oldBytes) {
		t.Fatalf("archive refresh changed unrelated trash bytes: %v", err)
	}
	var timestamp string
	if err := repo.DB.QueryRow("SELECT trashed_at FROM images WHERE id = ?", trashedID).Scan(&timestamp); err != nil || timestamp != old {
		t.Fatalf("archive refresh changed trash timestamp: %q, %v", timestamp, err)
	}
	var retained store.Operation
	if err := repo.DB.QueryRow("SELECT seq, kind, forward, inverse, created_at FROM operation_log WHERE seq = ?", history.Seq).
		Scan(&retained.Seq, &retained.Kind, &retained.Forward, &retained.Inverse, &retained.CreatedAt); err != nil || retained != *history {
		t.Fatalf("archive refresh changed unrelated history: before=%+v after=%+v err=%v", history, retained, err)
	}
	if top, err := repo.PeekUndo(); err != nil || top == nil || top.Seq != history.Seq+1 || top.Kind != "set_archived" {
		t.Fatalf("archive did not append exactly one history entry: %+v, %v", top, err)
	}
	after, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil || !reflect.DeepEqual(after, before) {
		t.Fatalf("archive refresh changed layout or discovered new files: before=%+v after=%+v err=%v", before, after, err)
	}
	if rowForName(d.workspace.ArchivedAssets, "a.png").ID != fixture.ids["a.png"] ||
		rowForName(d.workspace.Assets, "not-discovered.png").ID != 0 {
		t.Fatal("catalog did not reflect only the requested archive mutation")
	}
}

// Archive opens an existing repository with trash. Seed the persisted legacy
// trash state and history directly so this test does not exercise Trash moves.
func seedPersistedArchiveTrash(t *testing.T, repo *store.Repo, id int64) {
	t.Helper()
	source, err := repo.GetFilePath(id)
	if err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(repo.Path, ".loom", "trash", filepath.Base(source))
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(source, destination); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`UPDATE images SET file_path = ?, trashed = 1,
		trashed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, destination, id); err != nil {
		t.Fatal(err)
	}
	const kind = "set_trashed"
	step := func(trashed bool) string {
		return fmt.Sprintf(`{"kind":"set_trashed","payload":{"imageId":%d,"trashed":%t}}`, id, trashed)
	}
	if err := repo.RecordOperation(kind, step(true), step(false)); err != nil {
		t.Fatal(err)
	}
}

func seedNativeArchiveFixture(t *testing.T) nativeArrangeFixture {
	t.Helper()
	input := chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 80}},
		Edges: []chronolayout.Edge{{Source: "a", Target: "b"}},
	}
	fixture := seedNativeArrangeFixture(t, "Native Archive", input, nativeArrangeFixtureOptions{})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func assertNativeCardSelection(t *testing.T, window *ui.Tester, fixture nativeArrangeFixture) {
	t.Helper()
	canvasPointerCard(t, window, fixture, "a.png", true)
	canvasPointerCard(t, window, fixture, "b.png", true)
}

func launchArchivePaletteAction(t *testing.T, d *Desktop, dispatch *queuedDispatcher, window *ui.Tester, action, label string) {
	t.Helper()
	queueArchivePaletteAction(t, window, label)
	id := d.assetLifecycleCommandID
	if id == 0 {
		t.Fatalf("archive command %q did not enqueue", label)
	}
	awaitCommand(t, d.owner, id)
	for passes := 0; passes < 4 && d.assetLifecycleCommandID == id; passes++ {
		awaitUpdate(t, dispatch)()
		window.Frame()
	}
	if d.assetLifecycleCommandID != 0 || len(d.paletteRecentIDs) == 0 || d.paletteRecentIDs[0] != action {
		t.Fatalf("archive command %q failed or did not reconcile: pending=%d recents=%v error=%q", label, d.assetLifecycleCommandID, d.paletteRecentIDs, d.errorText)
	}
}

func queueArchivePaletteAction(t *testing.T, window *ui.Tester, label string) {
	t.Helper()
	window.Key(ui.Cmd, ui.KeyK)
	window.Type(label)
	option, found := window.AccessByRole(ui.RoleListItem, label)
	if !found || option.Disabled {
		t.Fatalf("archive command %q unavailable: %+v found=%t texts=%q", label, option, found, window.Texts())
	}
	window.ClickAt(ui.Point{X: option.Bounds.X + option.Bounds.W/2, Y: option.Bounds.Y + option.Bounds.H/2})
}
