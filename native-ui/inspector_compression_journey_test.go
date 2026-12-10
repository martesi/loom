package nativeui

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"

	"loom/internal/service"
	"loom/internal/store"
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
	awaitInspectorCompression(t, desktop, dispatcher)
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
	awaitInspectorCompression(t, desktop, dispatcher)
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

func TestNativeInspectorReplacesRepresentationAndKeepsAsset(t *testing.T) {
	if !service.InspectorReplacementSupported("example.png") {
		t.Skip("still replacement requires Linux or Windows")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg is required for the mounted compression journey")
	}
	desktop, dispatcher, tester, fixture := openInspectorCompressionFixture(t)
	id := fixture.ids["a.png"]
	originalPath := filepath.Join(fixture.path, "a.png")
	original, err := os.ReadFile(originalPath)
	if err != nil {
		t.Fatal(err)
	}
	tags := &service.TagService{}
	if _, err := tags.AddTag(fixture.path, id, "keep"); err != nil {
		t.Fatal(err)
	}
	disk := &service.ImageService{}
	initial, err := disk.GetImage(fixture.path, id)
	if err != nil {
		t.Fatal(err)
	}
	clickAssetListItem(t, tester, desktop, id, "a.png")
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	awaitInspectorReady(t, desktop, dispatcher, tester)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("%s: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	read := func(path string) []byte {
		t.Helper()
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	click("Replace original")
	click("Cancel replacement")
	if !bytes.Equal(read(originalPath), original) {
		t.Fatal("cancel changed the original")
	}
	click("Replace original")
	click("Confirm replacement")
	awaitInspectorCompression(t, desktop, dispatcher)
	tester.Frame()

	replaced := rowForName(desktop.workspace.Assets, "a.webp")
	if desktop.errorText != "" || replaced.ID != id || replaced.ID != desktop.selectedID ||
		replaced.Placed != initial.Placed || replaced.SourceFingerprint == "" {
		t.Fatalf("replacement did not select the original identity: %+v; error=%q", replaced, desktop.errorText)
	}
	if _, err := os.Stat(originalPath); !os.IsNotExist(err) {
		t.Fatalf("original remains active after replacement: %v", err)
	}
	encoded := read(replaced.FilePath)
	if pixels, format, err := image.Decode(bytes.NewReader(encoded)); err != nil || format != "webp" || pixels.Bounds().Size() != image.Pt(32, 24) {
		t.Fatalf("invalid compressed representation: %s %v", format, err)
	}
	check := func(path string, before service.LibraryRow) service.LibraryRow {
		t.Helper()
		rows, err := (&service.LibraryService{}).ListImages(fixture.path, service.LibraryQuery{})
		if err != nil {
			t.Fatal(err)
		}
		got := rowForName(rows, filepath.Base(path))
		preserved, err := tags.TagsForImage(fixture.path, id)
		if err != nil || len(preserved) != 1 || preserved[0].Name != "keep" ||
			got.ID != id || got.FilePath != path || got.SourceRevision <= before.SourceRevision ||
			got.SourceFingerprint == before.SourceFingerprint {
			t.Fatalf("wrong identity, metadata, or preview version: %+v; tags=%+v error=%v", got, preserved, err)
		}
		return got
	}
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.DB.Exec(`CREATE TRIGGER reject_replacement_replay BEFORE UPDATE ON settings
		WHEN NEW.key = 'undo_cursor' BEGIN SELECT RAISE(ABORT, 'injected cursor failure'); END`); err != nil {
		t.Fatal(err)
	}
	undo := &service.UndoService{}
	if result, err := undo.Undo(fixture.path); err != nil || result == nil || result.Applied ||
		!strings.Contains(result.Error, "injected cursor failure") {
		t.Fatalf("cursor error did not reject Undo: %+v %v", result, err)
	}
	if current, err := disk.GetImage(fixture.path, id); err != nil || current.FilePath != replaced.FilePath ||
		!bytes.Equal(read(replaced.FilePath), encoded) {
		t.Fatalf("failed Undo changed the catalog or bytes: %+v %v", current, err)
	}
	if _, err := repo.DB.Exec(`DROP TRIGGER reject_replacement_replay`); err != nil {
		t.Fatal(err)
	}
	if result, err := undo.Undo(fixture.path); err != nil || !result.Applied {
		t.Fatalf("Undo result=%+v err=%v", result, err)
	}
	restored := check(originalPath, replaced)
	if !bytes.Equal(read(originalPath), original) {
		t.Fatal("Undo did not restore the original bytes")
	}
	if result, err := undo.Redo(fixture.path); err != nil || !result.Applied {
		t.Fatalf("Redo result=%+v err=%v", result, err)
	}
	check(replaced.FilePath, restored)
	if !bytes.Equal(read(replaced.FilePath), encoded) {
		t.Fatal("Redo did not restore the encoded bytes")
	}
	if err := os.Rename(replaced.FilePath, replaced.FilePath+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replaced.FilePath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	if result, err := undo.Undo(fixture.path); err != nil || result == nil || result.Applied ||
		!strings.Contains(result.Error, "selected file changed") {
		t.Fatalf("Undo acted on an externally changed file: %+v %v", result, err)
	}
	if !bytes.Equal(read(replaced.FilePath), encoded) {
		t.Fatal("rejected Undo did not preserve the external file")
	}
}

func TestNativeInspectorCompressesVideo(t *testing.T) {
	testInspectorVideoCompression(t, false)
}

func TestNativeInspectorReplacesVideo(t *testing.T) {
	if !service.InspectorReplacementSupported("example.mp4") {
		t.Skip("guarded replacement is Windows-only")
	}
	testInspectorVideoCompression(t, true)
}

func testInspectorVideoCompression(t *testing.T, replace bool) {
	t.Helper()
	if !service.LightboxExportSupported() {
		t.Skip("confined staging requires Linux or Windows")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg is required for the mounted compression journey")
	}
	fixture := seedNativeArrangeFixture(t, "Video compression", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	source := filepath.Join(fixture.path, "clip.mp4")
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi",
		"-i", "color=c=red:s=32x24:d=0.25", "-f", "lavfi", "-i", "sine=duration=0.25",
		"-c:v", "mpeg4", "-c:a", "aac", source)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("seed video: %v %s", err, out)
	}
	original, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	asset := rowForName(desktop.workspace.Assets, "clip.mp4")
	if asset.ID == 0 {
		t.Fatal("video was not registered")
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("%s: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	openInspector := func() {
		t.Helper()
		clickAssetListItem(t, tester, desktop, asset.ID, "clip.mp4")
		tester.Key(ui.Cmd, ui.KeyI)
		tester.Frame()
		awaitInspectorReady(t, desktop, dispatcher, tester)
	}
	testOutput := func(id int64, path string) {
		t.Helper()
		if desktop.errorText != "" || desktop.selectedID != id {
			t.Fatalf("video result selection=%d error=%q", desktop.selectedID, desktop.errorText)
		}
		cmd := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "stream=codec_name",
			"-of", "default=noprint_wrappers=1:nokey=1", path)
		if out, err := cmd.CombinedOutput(); err != nil || !slices.Equal(strings.Fields(string(out)), []string{"h264", "aac"}) {
			t.Fatalf("video did not retain both streams: %s %v", out, err)
		}
	}
	openInspector()
	if !service.InspectorReplacementSupported(source) && slices.Contains(tester.Texts(), "Replace original") {
		t.Fatal("Inspector offers video replacement on an unsupported platform")
	}
	if !replace {
		click("Compress copy")
		awaitInspectorCompression(t, desktop, dispatcher)
		tester.Frame()
		copy := rowForName(desktop.workspace.Assets, "clip (1).mp4")
		if copy.ID == 0 || copy.ID == asset.ID {
			t.Fatalf("compression did not import a new video: %+v", copy)
		}
		testOutput(copy.ID, copy.FilePath)
		if body, err := os.ReadFile(source); err != nil || !bytes.Equal(body, original) {
			t.Fatalf("video copy changed original: %v", err)
		}
		return
	}
	click("Replace original")
	click("Confirm replacement")
	awaitInspectorCompression(t, desktop, dispatcher)
	tester.Frame()
	testOutput(asset.ID, source)
	if result, err := (&service.UndoService{}).Undo(fixture.path); err != nil || !result.Applied {
		t.Fatalf("Undo replacement: %+v %v", result, err)
	}
	if body, err := os.ReadFile(source); err != nil || !bytes.Equal(body, original) {
		t.Fatalf("Undo did not restore original video bytes: %v", err)
	}
}

// The first Windows codec process can take longer to start on a fresh
// installation than an ordinary repository load.
func awaitInspectorCompression(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher) {
	t.Helper()
	timer := time.NewTimer(12 * time.Second)
	defer timer.Stop()
	for desktop.loading {
		select {
		case update := <-dispatcher.updates:
			update()
		case <-timer.C:
			t.Fatal("compression did not finish")
		}
	}
}
