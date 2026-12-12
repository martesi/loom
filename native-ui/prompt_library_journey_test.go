package nativeui

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestDesktopPromptLibraryBrowseJourneyFromRecentAndReopen(t *testing.T) {
	isolateConfigDir(t)
	path, imageCount := seedPromptLibraryRepository(t, "Prompt Library Journey", []promptLibraryFixtureSeed{
		{name: "Café landscape", text: "Misty valley morning", negative: "watermark text", usage: 2},
		{name: "Portrait", text: "Studio portrait lighting", negative: "extra blur", usage: 1},
		{text: "Untitled prompt details stay unnamed", negative: "no title", usage: 0},
	})
	seedPromptLibraryBrowseAssociations(t, path)
	wantPrompts, err := (&service.PromptService{}).ListPrompts(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(wantPrompts) != 3 || wantPrompts[0].UsageCount != 0 || wantPrompts[1].UsageCount != 1 || wantPrompts[2].UsageCount != 2 {
		t.Fatalf("persisted prompt order/usage = %#v", wantPrompts)
	}

	desktop, dispatcher, tester := newPromptLibraryDesktop(t)
	openPromptLibraryRepositoryFromRecent(t, desktop, dispatcher, tester, path, "Prompt Library Journey", imageCount)
	if len(desktop.workspace.Assets) != imageCount {
		t.Fatalf("fixture assets = %d, want %d", len(desktop.workspace.Assets), imageCount)
	}
	wantGeometry := map[int64]struct {
		width, height int
		x, y, w, h    float64
	}{
		1: {width: 512, height: 384, x: 12.5, y: -34.25, w: 256, h: 192},
		2: {width: 640, height: 480, x: 410, y: 220, w: 144, h: 192},
		3: {width: 300, height: 400, x: -80, y: 55.5, w: 300, h: 210},
	}
	if len(desktop.workspace.Canvas.Images) != len(wantGeometry) {
		t.Fatalf("loaded canvas images = %d, want %d", len(desktop.workspace.Canvas.Images), len(wantGeometry))
	}
	for _, image := range desktop.workspace.Canvas.Images {
		want, found := wantGeometry[image.ID]
		if !found || !image.Placed || image.Width != want.width || image.Height != want.height || image.CanvasX != want.x || image.CanvasY != want.y || image.CanvasW != want.w || image.CanvasH != want.h {
			t.Fatalf("loaded canvas image did not preserve seeded metadata and geometry: %#v, want %#v", image, want)
		}
	}
	beforeSQLiteState, err := snapshotSQLiteLogicalState(filepath.Join(path, ".loom", "db.sqlite"))
	if err != nil {
		t.Fatalf("snapshot SQLite state after workspace load: %v", err)
	}

	openPromptLibraryFromToolbar(t, tester)
	if !desktop.promptLibrary.open {
		t.Fatal("repository menu did not open the prompt library")
	}
	if !tester.Focused("Search prompts") {
		t.Fatal("opening the prompt library did not focus its search field")
	}
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Prompt library"); !ok {
		t.Fatalf("prompt library is not exposed as a dialog: %q", tester.Texts())
	}
	awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	if len(desktop.promptLibrary.items) != len(wantPrompts) || desktop.promptLibrary.query != "" || desktop.promptLibrary.selectedID != 0 {
		t.Fatalf("initial prompt library state = %#v", desktop.promptLibrary)
	}
	closeButton, found := tester.AccessByRole(ui.RoleButton, "Close prompt library")
	if !found || !closeButton.Focusable {
		t.Fatalf("prompt library has no keyboard-focusable Close action: %#v", closeButton)
	}
	writeScreenshot(t, "prompt-library-desktop-close", tester.Image())
	for tab := 0; tab < 12 && !tester.Focused("Close prompt library"); tab++ {
		tester.Key(0, ui.KeyTab)
		tester.Frame()
	}
	if !tester.Focused("Close prompt library") {
		t.Fatal("Tab navigation could not reach the prompt library Close action")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.promptLibrary.open {
		t.Fatal("keyboard-activating Close did not dismiss the prompt library")
	}
	openPromptLibraryFromToolbar(t, tester)
	awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	if desktop.promptLibrary.query != "" || desktop.promptLibrary.selectedID != 0 {
		t.Fatalf("reopened prompt library did not reset after Close: state=%#v", desktop.promptLibrary)
	}
	for index, prompt := range wantPrompts {
		label := fmt.Sprintf("%s, %d uses", libraryPromptName(LibraryPrompt{
			Name: prompt.Name, Text: prompt.Text,
		}), prompt.UsageCount)
		row, found := tester.Find(label)
		if !found {
			t.Fatalf("ordered prompt row %q is missing: %q", label, tester.Texts())
		}
		if index > 0 {
			previous := wantPrompts[index-1]
			previousLabel := fmt.Sprintf("%s, %d uses", libraryPromptName(LibraryPrompt{
				Name: previous.Name, Text: previous.Text,
			}), previous.UsageCount)
			previousRow, ok := tester.Find(previousLabel)
			if !ok || row.Y <= previousRow.Y {
				t.Fatalf("native prompt order differs from service order: %q at y=%v after %q at y=%v", label, row.Y, previousLabel, previousRow.Y)
			}
		}
	}
	if tester.HasText("Use prompt") || tester.HasText("Create and attach") {
		t.Fatalf("browse-only prompt library exposed an attach/create action: %q", tester.Texts())
	}

	if err := tester.Click("Café landscape, 2 uses"); err != nil {
		t.Fatalf("select saved prompt: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	if desktop.promptLibrary.selectedID != wantPrompts[2].ID {
		t.Fatalf("selected prompt id=%d, want newest-list Cafe id=%d", desktop.promptLibrary.selectedID, wantPrompts[2].ID)
	}
	for _, text := range []string{"Misty valley morning", "Negative prompt", "watermark text", "Used 2 times"} {
		if !tester.HasText(text) {
			t.Fatalf("selected prompt details omit %q: %q", text, tester.Texts())
		}
	}

	for _, query := range []string{"Café", "Misty valley", "watermark"} {
		replacePromptLibrarySearch(t, tester, query)
		if !tester.HasText("Café landscape, 2 uses") {
			t.Fatalf("search %q did not match the expected name/text/negative field: %q", query, tester.Texts())
		}
		if tester.HasText("Portrait, 1 uses") {
			t.Fatalf("search %q unexpectedly matched a different prompt: %q", query, tester.Texts())
		}
	}
	replacePromptLibrarySearch(t, tester, "Studio portrait")
	if !tester.HasText("Portrait, 1 uses") || !tester.HasText("Select a prompt to inspect it.") || tester.HasText("Misty valley morning") {
		t.Fatalf("search did not hide the selected prompt's details: %q", tester.Texts())
	}
	if desktop.promptLibrary.selectedID != wantPrompts[2].ID {
		t.Fatalf("search cleared hidden selection: %d", desktop.promptLibrary.selectedID)
	}
	replacePromptLibrarySearch(t, tester, "")
	if !tester.HasText("Misty valley morning") {
		t.Fatalf("clearing search did not restore selected details: %q", tester.Texts())
	}
	replacePromptLibrarySearch(t, tester, "no title")
	unnamedRow := "Untitled prompt details stay unnamed, 0 uses"
	if !tester.HasText(unnamedRow) {
		t.Fatalf("negative-field search did not find unnamed prompt: %q", tester.Texts())
	}
	if err := tester.Click(unnamedRow); err != nil {
		t.Fatalf("select unnamed prompt: %v; texts=%q", err, tester.Texts())
	}
	if _, found := tester.AccessByRole(ui.RoleHeading, "(Unnamed)"); !found {
		t.Fatalf("unnamed prompt details heading does not match Wails: %q", tester.Texts())
	}

	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.promptLibrary.open {
		t.Fatal("Escape did not dismiss the prompt library")
	}
	openPromptLibraryFromToolbar(t, tester)
	awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	if desktop.promptLibrary.query != "" || desktop.promptLibrary.selectedID != 0 || !tester.HasText("Café landscape, 2 uses") {
		t.Fatalf("reopened prompt library did not reset its session and reload: state=%#v texts=%q", desktop.promptLibrary, tester.Texts())
	}
	tester.ClickAt(ui.Point{X: 5, Y: 5})
	tester.Frame()
	if desktop.promptLibrary.open {
		t.Fatal("outside click did not dismiss the prompt library")
	}
	if desktop.loading || desktop.workspace == nil || desktop.workspace.Repository.Path != path || desktop.promptLibrary.active != nil {
		t.Fatalf("browse journey has not completed its real loads at the comparison boundary: loading=%v workspace=%#v promptLibrary=%#v", desktop.loading, desktop.workspace, desktop.promptLibrary)
	}
	afterSQLiteState, err := snapshotSQLiteLogicalState(filepath.Join(path, ".loom", "db.sqlite"))
	if err != nil {
		t.Fatalf("snapshot SQLite state after prompt browsing: %v", err)
	}
	if !reflect.DeepEqual(afterSQLiteState, beforeSQLiteState) {
		t.Fatalf("browse changed logical SQLite state at the comparison boundaries:\n before=%#v\n after=%#v", beforeSQLiteState, afterSQLiteState)
	}
}
