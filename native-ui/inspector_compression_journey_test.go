package nativeui

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeInspectorCompressesAndRevealsAnUndoableCopy(t *testing.T) {
	if !service.LightboxExportSupported() {
		t.Skip("confined staging requires Linux or Windows")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg is required for the mounted compression journey")
	}
	desktop, dispatcher, tester, fixture := openInspectorCompressionFixture(t)
	source := filepath.Join(fixture.path, "a.png")
	original, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	clickAssetListItem(t, tester, desktop, fixture.ids["a.png"], "a.png")
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if err := tester.Click("Compress copy"); err != nil {
		t.Fatalf("compress copy: %v; %q", err, tester.Texts())
	}
	tester.Frame()
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()

	copy := rowForName(desktop.workspace.Assets, "a.webp")
	if copy.ID == 0 || copy.ID == fixture.ids["a.png"] || copy.ID != desktop.selectedID ||
		copy.Placed || desktop.inspector != nil || desktop.errorText != "" {
		t.Fatalf("copy was not revealed as a new unplaced asset: %+v; error=%q", copy, desktop.errorText)
	}
	encoded, err := os.ReadFile(copy.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	pixels, format, err := image.Decode(bytes.NewReader(encoded))
	if err != nil || format != "webp" || pixels.Bounds().Size() != image.Pt(32, 24) {
		t.Fatalf("copy is not a decoded WebP with the original dimensions: format=%q err=%v", format, err)
	}
	assertOriginal := func() {
		t.Helper()
		body, err := os.ReadFile(source)
		if err != nil || !bytes.Equal(body, original) {
			t.Fatalf("compression or its history changed the original: %v", err)
		}
	}
	assertOriginal()
	undo := &service.UndoService{}
	if _, err := undo.Undo(fixture.path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(copy.FilePath); !os.IsNotExist(err) {
		t.Fatalf("Undo did not remove only the copy: %v", err)
	}
	assertOriginal()
	if _, err := undo.Redo(fixture.path); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(copy.FilePath); err != nil || !bytes.Equal(body, encoded) {
		t.Fatalf("Redo did not restore the compressed bytes: %v", err)
	}
	assertOriginal()
}

func TestNativeInspectorCompressionRejectsChangedOriginal(t *testing.T) {
	if !service.LightboxExportSupported() {
		t.Skip("confined staging requires Linux or Windows")
	}
	desktop, dispatcher, tester, fixture := openInspectorCompressionFixture(t)
	clickAssetListItem(t, tester, desktop, fixture.ids["a.png"], "a.png")
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	awaitInspectorReady(t, desktop, dispatcher, tester)
	writePNG(t, filepath.Join(fixture.path, "a.png"), color.RGBA{R: 240, A: 255})
	if err := tester.Click("Compress copy"); err != nil {
		t.Fatalf("compress changed original: %v; %q", err, tester.Texts())
	}
	tester.Frame()
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.errorText != "Workspace error: The original image changed. Refresh the repository and try again." {
		t.Fatalf("changed source was not reported: %q", desktop.errorText)
	}
	if _, err := os.Stat(filepath.Join(fixture.path, "a.webp")); !os.IsNotExist(err) {
		t.Fatalf("changed source created an output: %v", err)
	}
}

func openInspectorCompressionFixture(t *testing.T) (*Desktop, *queuedDispatcher, *ui.Tester, nativeArrangeFixture) {
	t.Helper()
	fixture := seedNativeArrangeFixture(t, "Inspector compression", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	return desktop, dispatcher, tester, fixture
}
