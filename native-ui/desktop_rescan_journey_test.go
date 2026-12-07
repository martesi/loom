package nativeui

import (
	"context"
	"errors"
	"image/color"
	"path/filepath"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeSettingsRescanReloadsSQLiteWorkspaceAndPromotesOnlyOnSuccess(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Rescan journey", []paletteWorkspaceAsset{{name: "existing.png"}})
	desktop := &Desktop{workspace: workspace, page: assetsPage, generation: 1}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, 1000, 700)
	openPaletteCommand(t, tester, "open settings")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("open repository settings: %v", err)
	}
	newAssetPath := filepath.Join(workspace.Repository.Path, "rescanned.png")
	writePNG(t, newAssetPath, color.RGBA{R: 200, G: 40, B: 150, A: 255})
	desktop.paletteRescan = func(context.Context, string) (int, error) {
		return 0, errors.New("injected rescan failure")
	}
	if err := tester.Click("Rescan repository"); err != nil {
		t.Fatalf("start failed repository rescan: %v", err)
	}
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	if desktop.paletteRescanError != "injected rescan failure" || len(desktop.workspace.Assets) != 1 {
		t.Fatalf("failed rescan changed workspace: error=%q assets=%d", desktop.paletteRescanError, len(desktop.workspace.Assets))
	}
	if !tester.HasText("Repository rescan failed: injected rescan failure") {
		t.Fatalf("rescan failure feedback is missing: %q", tester.Texts())
	}
	for _, id := range desktop.paletteRecentIDs {
		if id == "rescan-repository" {
			t.Fatalf("failed rescan was promoted to recent: %v", desktop.paletteRecentIDs)
		}
	}

	desktop.paletteRescan = nil
	if err := tester.Click("Rescan repository"); err != nil {
		t.Fatalf("retry repository rescan: %v", err)
	}
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	if desktop.paletteRescanError != "" || len(desktop.workspace.Assets) != 2 || !tester.HasText("Repository rescanned.") {
		t.Fatalf("successful rescan did not reload the current workspace: error=%q assets=%d texts=%q", desktop.paletteRescanError, len(desktop.workspace.Assets), tester.Texts())
	}
	if len(desktop.paletteRecentIDs) == 0 || desktop.paletteRecentIDs[0] != "rescan-repository" {
		t.Fatalf("successful rescan was not promoted to recent: %v", desktop.paletteRecentIDs)
	}
	found := false
	for _, row := range desktop.workspace.Assets {
		if row.FileName == "rescanned.png" {
			found = row.ID > 0
		}
	}
	if !found {
		t.Fatal("rescan did not load the newly registered SQLite asset")
	}
	images, err := service.ListImagesContext(context.Background(), workspace.Repository.Path, service.LibraryQuery{Status: "all"})
	if err != nil || len(images) != 2 {
		t.Fatalf("rescanned SQLite image count = %d, %v; want 2", len(images), err)
	}
}

func TestNativeRescanInstallsWorkspaceBeforeLaterRepositoryCommands(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Rescan command ordering", []paletteWorkspaceAsset{{name: "existing.png"}})
	desktop := &Desktop{workspace: workspace, page: assetsPage, generation: 1}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	openRescan := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(openRescan)
	desktop.paletteRescan = func(context.Context, string) (int, error) {
		close(started)
		<-release
		return 0, nil
	}
	tester := ui.NewTester(desktop.View, 1000, 700)
	openPaletteCommand(t, tester, "open settings")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("open repository settings: %v", err)
	}
	if err := tester.Click("Rescan repository"); err != nil {
		t.Fatalf("start serialized rescan: %v", err)
	}
	awaitSignal(t, started, "rescan operation start")

	laterStarted := make(chan struct{})
	defaultExecutor := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == placeCommand {
			close(laterStarted)
		}
		return defaultExecutor(command)
	})
	laterID, accepted := desktop.owner.Accept(repositoryCommand{kind: placeCommand, session: "after-rescan"})
	if !accepted {
		t.Fatal("later command was rejected")
	}
	select {
	case <-laterStarted:
		t.Fatal("later repository command started while rescan was still running")
	default:
	}

	openRescan()
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	awaitSignal(t, laterStarted, "command after workspace installation")
	awaitCommand(t, desktop.owner, laterID)
	if len(desktop.workspace.Assets) != 1 || desktop.paletteRescanPending {
		t.Fatalf("rescan UI state was not installed before next command: assets=%d pending=%t", len(desktop.workspace.Assets), desktop.paletteRescanPending)
	}
}

func awaitPaletteRescan(t *testing.T, desktop *Desktop, tester *ui.Tester, dispatcher *queuedDispatcher) {
	t.Helper()
	for desktop.paletteRescanPending {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
}
