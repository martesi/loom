package nativeui

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

func openRecentMenu(view *ui.Tester) error {
	if err := view.Click("Repository actions"); err != nil {
		return err
	}
	view.Frame()
	view.Key(0, ui.KeyHome)
	view.Key(0, ui.KeyDown)
	view.Key(0, ui.KeyRight)
	view.Frame()
	return nil
}

// MyGo follows platform conventions: Windows menu navigation reaches
// disabled rows, while Linux and macOS skip them.
func focusFirstRecentChoice(t *testing.T, view *ui.Tester, current string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if !view.Focused(current) {
			t.Fatalf("expected Windows focus on disabled current row %q", current)
		}
		view.Key(0, ui.KeyDown)
		view.Frame()
	}
}

func TestNativeFileMenuAndRecentFocus(t *testing.T) {
	isolateConfigDir(t)
	alpha := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	beta := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Beta"))
	desktop, _, tester := openNativeArrangeJourney(t, alpha.Path, 680, 480)
	desktop.repoWindowIsOpen = func(path string) bool { return path == beta.Path }
	for _, size := range [][2]float32{{680, 480}, {1200, 800}} {
		tester.Resize(size[0], size[1])
		tester.Frame()
		if _, ok := tester.AccessNamed("Switch repository"); ok {
			t.Fatal("unexpected flat switcher")
		}
		if err := tester.Click("Repository actions"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		for _, s := range []string{"Open Repository…", "Open Recent", "Create New Repo…", "Settings…"} {
			if _, ok := tester.AccessByRole(ui.RoleMenuItem, s); !ok {
				t.Fatalf("missing %s: %q", s, tester.Texts())
			}
		}
		if tester.HasText("Beta") {
			t.Fatal("recent entries leaked into first level")
		}
		tester.Key(0, ui.KeyHome)
		tester.Key(0, ui.KeyDown)
		tester.Key(0, ui.KeyRight)
		tester.Frame()
		focusFirstRecentChoice(t, tester, "Alpha")
		current, a := tester.AccessNamed("Alpha")
		other, b := tester.AccessNamed("Beta")
		if !a || !b || !current.Checked || !current.Disabled || other.Checked || other.Disabled || !other.Focused || other.Description != "Open" {
			t.Fatalf("submenu current=%+v other=%+v visible=%q", current, other, tester.Texts())
		}
		// A visible marker for the current workspace never turns it into a switch action.
		tester.ClickAt(ui.Point{X: current.Bounds.X + current.Bounds.W/2, Y: current.Bounds.Y + current.Bounds.H/2})
		tester.Frame()
		if _, remains := tester.AccessNamed("Alpha"); !remains || desktop.workspace.Repository.Path != alpha.Path || desktop.loading {
			t.Fatal("clicking the current disabled repository closed the menu or reopened the workspace")
		}
		tester.Key(0, ui.KeyLeft)
		tester.Frame()
		if !tester.Focused("Open Recent") {
			t.Fatal("Left did not restore parent")
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if desktop.workspace.Repository.Path != alpha.Path || desktop.loading || !tester.Focused("Repository actions") {
			t.Fatal("Escape lost source or trigger")
		}
	}
}

func TestStartupARecentArrowsAndActivation(t *testing.T) {
	for _, sz := range [][2]float32{{680, 480}, {1200, 800}} {
		repos := []repoapp.Repository{{ID: "alpha", Name: "Alpha", Path: "/Alpha"}, {ID: "beta", Name: "Beta", Path: "/Beta"}}
		var opened string
		tester := ui.NewTester(Landing(repos, LandingActions{SelectRepo: func(id string) { opened = id }}), sz[0], sz[1])
		for range 3 {
			tester.Key(0, ui.KeyTab)
		}
		tester.Key(0, ui.KeyDown)
		if !tester.Focused("Beta, /Beta, 0 images, ") || opened != "" {
			t.Fatalf("moving through recent repositories must only focus Beta: %q %v", opened, tester.AccessAll())
		}
		tester.Key(0, ui.KeyUp)
		tester.Key(0, ui.KeyEnter)
		if opened != "alpha" {
			t.Fatalf("Enter opened %q", opened)
		}
	}
}

type fileMenuPicker func(context.Context, string) (string, error)

func (f fileMenuPicker) PickDirectory(ctx context.Context, title string) (string, error) {
	return f(ctx, title)
}

func TestNativeFileMenuPickerKeepsSource(t *testing.T) {
	isolateConfigDir(t)
	source := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Source"))
	target := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Target"))
	d, _, tester := openNativeArrangeJourney(t, source.Path, 1200, 800)
	var dispatched []string
	d.openRepositoryWindow = func(path string, _ func()) error { dispatched = append(dispatched, path); return nil }
	original, generation := d.workspace, d.generation
	for _, tc := range []struct {
		title, path string
		err         error
		count       int
	}{
		{"Open Repository", "", nil, 0},
		{"Create New Repo", target.Path, nil, 1},
		{"Open Repository", source.Path, nil, 1},
		{"Open Repository", target.Path, nil, 2},
		{"Open Repository", "", errors.New("synthetic picker failure"), 2},
	} {
		picked := false
		d.workspacePicker = fileMenuPicker(func(ctx context.Context, title string) (string, error) {
			if title != tc.title || picked {
				t.Fatalf("unexpected picker %q", title)
			}
			picked = true
			return tc.path, tc.err
		})
		if err := tester.Click("Repository actions"); err != nil {
			t.Fatal(err)
		}
		if err := tester.Click(tc.title + "…"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		if !picked || len(dispatched) != tc.count || d.workspace != original || d.generation != generation || !tester.Focused("Repository actions") {
			t.Fatalf("picker %q: called=%v destinations=%v focus=%v", tc.title, picked, dispatched, tester.Focused("Repository actions"))
		}
		if tc.err != nil {
			assertUnifiedActionFailure(t, d, tester, "Couldn’t open the folder picker", "Try again.")
		}
	}
	for _, path := range dispatched {
		if path != target.Path {
			t.Fatal(path)
		}
	}
}

func TestNativeFileMenuRefreshDoesNotReopenCurrentDatabase(t *testing.T) {
	isolateConfigDir(t)
	source := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Current"))
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	d.openRepository(source.Path)
	awaitDesktopLoad(t, d, dispatcher)
	view := ui.NewTester(d.View, float32(680), float32(480))
	view.Frame()
	target := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Added"))
	// A transient lock on the active catalog must not obstruct menu refresh
	// or produce a bogus unreadable-repository warning.
	db, err := sql.Open("sqlite", sqliteFileURI(filepath.Join(source.Path, ".loom", "db.sqlite"), "rw"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA locking_mode=EXCLUSIVE; BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("ROLLBACK")
	if err := view.Click("Repository actions"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	for !slices.ContainsFunc(d.recent, func(r repoapp.Repository) bool { return r.Path == target.Path }) {
		awaitUpdate(t, dispatcher)()
		view.Frame()
	}
	if d.recentWarning != "" {
		t.Fatal(d.recentWarning)
	}
	if err := view.Click("Open Recent"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if row, ok := view.AccessNamed(source.Name); !ok || !row.Checked || !row.Disabled || !view.HasText(target.Name) {
		t.Fatalf("recent menu lost checked source or new target: %v", view.Texts())
	}
}
