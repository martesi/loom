package nativeui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"loom/internal/service"
)

func TestNativeInspectorPaletteCompressionAndFileManager(t *testing.T) {
	desktop, dispatcher, tester, fixture := openInspectorCompressionFixture(t)
	reveals := make(chan string, 1)
	desktop.revealInFileManager = func(path string) error {
		reveals <- path
		return nil
	}
	clickAssetListItem(t, tester, desktop, fixture.ids["a.png"], "a.png")
	if service.LightboxExportSupported() {
		openPaletteCommand(t, tester, "compress selected asset")
		awaitInspectorReady(t, desktop, dispatcher, tester)
		if !tester.Focused("Compress copy") {
			t.Fatalf("palette did not focus the Inspector compression action: %q", tester.Texts())
		}
		if err := tester.Click("Close Inspector"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	openPaletteCommand(t, tester, "show in file manager")
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	await := func() string {
		t.Helper()
		for {
			select {
			case update := <-dispatcher.updates:
				update()
				tester.Frame()
			case path := <-reveals:
				return path
			case <-timer.C:
				t.Fatalf("system reveal did not start: %v; %q", desktop.errorText, tester.Texts())
			}
		}
	}
	source := filepath.Join(fixture.path, "a.png")
	if path := await(); path != source || desktop.assetFolder != nil {
		t.Fatalf("system reveal did not use the selected file without changing Loom's view: %q", path)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	openPaletteCommand(t, tester, "show in file manager")
	for desktop.errorText == "" {
		select {
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case path := <-reveals:
			t.Fatalf("the launcher received a stale file: %q", path)
		case <-timer.C:
			t.Fatal("stale file did not produce an error")
		}
	}
}
