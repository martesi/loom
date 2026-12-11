package nativeui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestWorkspaceHeaderOpensAnotherWindowWithoutReplacingSource(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Source Project"))
	second := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Target Project"))
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	d.openRepository(first.Path)
	awaitDesktopLoad(t, d, dispatcher)
	tester := ui.NewTester(d.View, 1200, 800)
	clickAssetListItem(t, tester, d, 1, "portrait.png")
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	d.pairingFilter = pairingPaired
	source, generation := d.workspace, d.generation
	var requested []string
	d.openRepositoryWindow = func(path string) error {
		requested = append(requested, path)
		return nil
	}

	for range 2 {
		if err := tester.Click("Switch repository"); err != nil {
			t.Fatal(err)
		}
		if err := tester.Click(second.Name); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	d.switchRecentRepository(first.Path)
	if len(requested) != 2 || requested[0] != second.Path || requested[1] != second.Path {
		t.Fatalf("header requests = %q, want only the two requests for %s", requested, second.Path)
	}
	if d.workspace != source || d.generation != generation || d.loading || d.selectedID != 1 ||
		d.page != canvasPage || d.pairingFilter != pairingPaired {
		t.Fatalf("source state changed: loading %v; selection %d; page %v; pairing %v",
			d.loading, d.selectedID, d.page, d.pairingFilter)
	}
}

func TestLandingRecentFocusesExistingRepositoryWithoutLoadingIt(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Source Project"))
	second := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Target Project"))
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	d.openRepository(second.Path)
	awaitDesktopLoad(t, d, dispatcher)
	tester := ui.NewTester(d.View, 1200, 800)
	if err := tester.Click("Recent"); err != nil {
		t.Fatal(err)
	}
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()

	requested := make(chan string, 1)
	d.claimRepositoryWindow = func(_ context.Context, path string) (bool, error) {
		requested <- path
		return false, nil // The host already focused the other window.
	}
	d.workspaceLoader = func(context.Context, repoapp.Repository) (*WorkspaceData, error) {
		return nil, errors.New("an already open repository was loaded again")
	}
	for _, repo := range d.recent {
		if repo.Path == first.Path {
			label := fmt.Sprintf("%s, %s, 1 image, %s", repo.Name, repo.Path, repo.OpenedAt)
			if err := tester.Click(label); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	awaitDesktopLoad(t, d, dispatcher)
	select {
	case path := <-requested:
		if path != first.Path {
			t.Fatalf("requested %q, want %q", path, first.Path)
		}
	default:
		t.Fatal("landing selection did not ask the host to claim the existing window")
	}
	if d.workspace != nil || d.errorText != "" {
		t.Fatalf("landing navigated after the host focused an existing window: %s", d.errorText)
	}
}

func TestClosedWindowReservesRepositoryUntilAcceptedCameraSaveDrains(t *testing.T) {
	isolateConfigDir(t)
	path, _ := createZoomJourneyRepository(t)
	serviceAPI := &service.ImageService{}
	old, _, _ := openCameraCloseReopenCanvas(t, path)
	started, release := installHeldZoomSave(t, old)
	defer release()
	first := service.Viewport{X: 20, Y: 3, Zoom: 1.3}
	old.changeCamera(first)
	awaitSignal(t, started, "accepted outgoing camera save")

	// Exercise the real host's close bookkeeping without starting an OS window.
	window := &mygo.Window{}
	host := &desktopWindows{
		open:    map[*mygo.Window]desktopWindow{window: {desktop: old, path: path}},
		closing: make(map[*mygo.Window]desktopWindow),
	}
	host.remove(window)
	if !host.repositoryClosing(path) || host.findRepository(path, nil) != nil {
		t.Fatal("closed window lost its reservation or is still focusable")
	}
	if err := host.openRepository(path); !errors.Is(err, errRepositoryWindowClosing) {
		t.Fatalf("reopen while an accepted save is pending: %v", err)
	}

	release()
	host.draining.Wait()
	if host.err != nil || host.repositoryClosing(path) {
		t.Fatalf("reservation did not clear after successful drain: %v", host.err)
	}
	fresh, _, _ := openCameraCloseReopenCanvas(t, path)
	if fresh.workspace.Viewport != first {
		t.Fatalf("fresh window missed the accepted write: %+v", fresh.workspace.Viewport)
	}
	final := service.Viewport{X: 50, Y: 4, Zoom: 1.6}
	fresh.changeCamera(final)
	awaitCommand(t, fresh.owner, fresh.cameraCommandID)
	if got := getStoredZoomViewport(t, serviceAPI, path); got != final {
		t.Fatalf("new owner's camera save was not the last write: %+v", got)
	}
}
