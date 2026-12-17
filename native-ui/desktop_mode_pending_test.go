package nativeui

import (
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeCanvasModePendingInteraction(t *testing.T) {
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	for _, reduceMotion := range []bool{false, true} {
		label := "normal"
		if reduceMotion {
			label = "reduced motion"
		}
		t.Run(label, func(t *testing.T) {
			isolateConfigDir(t)
			fixture := seedNativeModeFixture(t, "Pending Canvas mode")
			d, dispatch, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
			tester.SetPreferences(ui.Preferences{ReduceMotion: reduceMotion})
			staging := t.TempDir()
			d.runOnUI(func() {
				d.fileClipboard = menuClipboard{tester}
				d.clipboardStageDir = staging
			})
			clickNativeCanvasMode(t, d, dispatch, tester, "edit")
			card := func() ui.Point { return canvasPointerCard(t, tester, fixture, "a.png", true).Center() }
			tester.ClickAt(canvasPointerCard(t, tester, fixture, "a.png", false).Center())
			tester.Frame()
			selected := fixture.ids["a.png"]
			if d.selectedID != selected {
				t.Fatal("fixture did not select the source mode card")
			}
			viewport := d.workspace.Viewport
			initialHistory := countNativeArrangeHistory(t, fixture.path)
			started, finish := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(finish) })
			t.Cleanup(release)
			d.modeLayoutCalculate = func(snapshot *service.LayoutSnapshot, mode string, width, spacing float64) ([]chronolayout.Box, error) {
				close(started)
				<-finish
				return nil, errors.New("internal detail not for the workspace notice")
			}

			if err := tester.Focus("View"); err != nil {
				t.Fatal(err)
			}
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			awaitSignal(t, started, "held Canvas computation")
			modeID := d.modeCommandID
			if events := tester.Announcements(); !slices.Contains(events, "Switching to View mode, calculating layout.") {
				t.Fatalf("pending mode was not announced: %q", events)
			}
			source, _ := tester.AccessByRole(ui.RoleToggleButton, "Edit")
			target, _ := tester.AccessByRole(ui.RoleToggleButton, "View")
			if modeID == 0 || !source.Checked || target.Checked || !source.Disabled || !target.Disabled || !target.Busy {
				t.Fatalf("Edit must stay selected while View is pending: Edit=%+v View=%+v", source, target)
			}
			if _, shown := tester.Find("Switching to View"); shown {
				t.Fatal("short switches must not flash a progress indicator")
			}
			tester.Advance(canvasModeIndicatorDelay + 20*time.Millisecond)
			progress, shown := tester.Find("Switching to View")
			target, _ = tester.AccessByRole(ui.RoleToggleButton, "View")
			if !shown || progress.X < target.Bounds.X || progress.X+progress.W > target.Bounds.X+target.Bounds.W {
				t.Fatalf("progress must be inside the destination only: progress=%+v destination=%+v", progress, target)
			}
			for range 5 {
				tester.ClickAt(target.Bounds.Center())
				tester.Key(0, ui.KeyEnter)
			}
			tester.Frame()
			before := card()
			tester.Drag(before, ui.Point{X: before.X + 66, Y: before.Y + 31})
			tester.Frame()
			if card() != before || d.arrangeCommandID != 0 || d.modeCommandID != modeID {
				t.Fatal("pending switch accepted a geometry edit or a duplicate mode request")
			}
			tester.RightClickAt(card())
			tester.Frame()
			if item, ok := tester.AccessByRole(ui.RoleMenuItem, "Archive"); !ok || !item.Disabled {
				t.Fatalf("pending Canvas menu must disable Archive: %+v", item)
			}
			if item, ok := tester.AccessByRole(ui.RoleMenuItem, "Find in Assets"); !ok || item.Disabled {
				t.Fatalf("pending Canvas menu must keep read-only navigation: %+v", item)
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			tester.Key(ui.Cmd, ui.KeyZ)
			tester.Key(ui.Cmd, ui.KeyV)
			tester.Frame()
			if d.arrangeCommandID != 0 || d.loading || d.modeCommandID != modeID {
				t.Fatal("pending switch accepted an Undo or Paste shortcut")
			}

			tester.ClickCount(card(), 2)
			tester.Frame()
			if d.lightbox == nil {
				t.Fatal("pending switch blocked read-only Lightbox")
			}
			if err := tester.Click("Close preview"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			tester.Scroll(ui.Point{X: 900, Y: 500}, 0, 40)
			tester.Frame()
			if viewport == d.workspace.Viewport {
				t.Fatal("pending switch blocked navigation on the source Canvas")
			}
			if d.selectedID != selected || d.workspace.Mode != "edit" {
				t.Fatal("pending switch lost the active selection or source")
			}

			if err := tester.Click("Assets"); err != nil {
				t.Fatal(err)
			}
			if err := tester.Click("Search Assets"); err != nil {
				t.Fatal(err)
			}
			tester.Type("a.png")
			tester.Frame()
			if field, ok := tester.AccessNamed("Search Assets"); !ok || field.Value != "a.png" {
				t.Fatalf("pending mode blocked Assets search: %+v", field)
			}
			if err := tester.Click("Asset list view"); err != nil {
				t.Fatal(err)
			}
			if err := tester.Click("Asset gallery view"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if field, ok := tester.AccessNamed("Search Assets"); !ok || field.Value != "a.png" {
				t.Fatalf("switching between Assets layouts lost search while pending: %+v", field)
			}
			openAssetMenu := func() {
				t.Helper()
				if err := tester.RightClick(assetListItemLabel(selected, "a.png")); err != nil {
					t.Fatal(err)
				}
			}
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			openAssetMenu()
			if item, ok := tester.AccessByRole(ui.RoleMenuItem, revealFileLabel()); !ok || item.Disabled {
				t.Fatalf("pending mode blocked read-only file reveal: %+v", item)
			}
			if err := tester.Focus("Copy"); err != nil {
				t.Fatal(err)
			}
			tester.Key(0, ui.KeyRight)
			tester.Frame()
			tester.Key(0, ui.KeyEnter)
			awaitRepositoryPhase(t, dispatch, func() bool {
				return !slices.Contains(tester.ClipboardData().Formats(), transfer.FileList)
			}, tester.Frame, "native file copy while switching modes")
			openAssetMenu()
			click("Copy")
			click("Copy as Path")
			awaitRepositoryPhase(t, dispatch, func() bool {
				return !slices.Equal(tester.ClipboardData().Formats(), []transfer.Format{transfer.Text})
			}, tester.Frame, "path copy while switching modes")
			if copied := tester.Clipboard(); filepath.Base(copied) != "a.png" || !filepath.IsAbs(copied) {
				t.Fatalf("pending mode clipboard wrote %q, want the absolute path of a.png", copied)
			}
			if err := tester.Click("Close Assets"); err != nil {
				t.Fatal(err)
			}

			release()
			outcome := finishNativeCanvasMode(t, d, dispatch, tester, modeID)
			tester.Advance(210 * time.Millisecond)
			alert, shown := tester.AccessByRole(ui.RoleAlert, canvasModeErrorPrefix+"View")
			source, _ = tester.AccessByRole(ui.RoleToggleButton, "Edit")
			target, _ = tester.AccessByRole(ui.RoleToggleButton, "View")
			if outcome.Status != commandFailed || !shown || alert.Description != "The layout could not be updated. Try again." ||
				!source.Checked || target.Disabled || d.selectedID != selected {
				t.Fatalf("failed switch did not restore the source controls: outcome=%+v alert=%+v", outcome, alert)
			}
			if tester.HasText("internal detail not for the workspace notice") {
				t.Fatal("mode failure reached the workspace through the camera dependency")
			}
			if countNativeArrangeHistory(t, fixture.path) != initialHistory {
				t.Fatal("failed switch changed the geometry history")
			}
			d.modeLayoutCalculate = nil
			clickNativeCanvasMode(t, d, dispatch, tester, "view")
			tester.Advance(canvasModeIndicatorDelay + 20*time.Millisecond)
			target, _ = tester.AccessByRole(ui.RoleToggleButton, "View")
			if _, shown := tester.Find("Switching to View"); shown || !target.Checked {
				t.Fatal("short successful retry flashed or retained the indicator")
			}
			if events := tester.Announcements(); !slices.Contains(events, "Switched to View mode.") {
				t.Fatalf("completed mode was not announced: %q", events)
			}
		})
	}
}
