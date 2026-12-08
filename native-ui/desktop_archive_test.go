package nativeui

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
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
			window.ClickAt(a.X+a.W/2, a.Y+a.H/2)
			window.ClickAtWith(ui.Shift, b.X+b.W/2, b.Y+b.H/2)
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
	chooseAssetStatusWithKeyboard(t, window, assetStatusArchived)
	clickAssetListItem(t, window, d, id, "b.png")
	launchArchivePaletteAction(t, d, dispatch, window, "unarchive-selection", "Unarchive")
	if d.assetStatus != assetStatusArchived || d.selectedID != 0 || len(d.workspace.ArchivedAssets) != 0 ||
		rowForName(d.workspace.Assets, "b.png").ID != id {
		t.Fatalf("unarchive did not update Assets and selection: mode=%v id=%d rows=%v", d.assetStatus, d.selectedID, d.workspace.ArchivedAssets)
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
	window.Key(ui.Cmd, ui.KeyK)
	window.Type(label)
	option, found := window.AccessByRole(ui.RoleListItem, label)
	if !found || option.Disabled {
		t.Fatalf("archive command %q unavailable: %+v found=%t texts=%q", label, option, found, window.Texts())
	}
	window.ClickAt(option.Bounds.X+option.Bounds.W/2, option.Bounds.Y+option.Bounds.H/2)
	id := d.archiveCommandID
	if id == 0 {
		t.Fatalf("archive command %q did not enqueue", label)
	}
	awaitCommand(t, d.owner, id)
	for passes := 0; passes < 4 && d.archiveCommandID == id; passes++ {
		awaitUpdate(t, dispatch)()
		window.Frame()
	}
	if d.archiveCommandID != 0 || len(d.paletteRecentIDs) == 0 || d.paletteRecentIDs[0] != action {
		t.Fatalf("archive command %q failed or did not reconcile: pending=%d recents=%v error=%q", label, d.archiveCommandID, d.paletteRecentIDs, d.errorText)
	}
}
