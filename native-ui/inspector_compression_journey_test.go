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

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestNativeCompressionCreatesAnUndoableCopy(t *testing.T) {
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
	state := openPhotoCompression(t, desktop, dispatcher, tester, fixture, "copy")
	clickDrawerPaletteControl(t, tester, "Compress")
	awaitPhotoCompression(t, dispatcher, tester, state)
	copy := rowForName(desktop.workspace.Assets, "a.webp")
	if copy.ID == 0 || copy.ID == fixture.ids["a.png"] || copy.Placed ||
		!slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{fixture.ids["a.png"]}) || state.notice != "1 compressed" {
		t.Fatalf("copy did not preserve active source selection and create one unplaced asset: %+v; status=%q", copy, state.notice)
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
	tester.Key(ui.Cmd, ui.KeyZ)
	tester.Frame()
	if desktop.arrangeCommandID != 0 {
		t.Fatal("Undo crossed the active compression dialog")
	}
	clickDrawerPaletteControl(t, tester, "Close operation")
	tester.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, desktop, dispatcher, tester, "Undo complete.")
	if _, err := os.Stat(copy.FilePath); !os.IsNotExist(err) {
		t.Fatalf("Undo did not remove only the copy: %v", err)
	}
	assertOriginal()
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, desktop, dispatcher, tester, "Redo complete.")
	if body, err := os.ReadFile(copy.FilePath); err != nil || !bytes.Equal(body, encoded) {
		t.Fatalf("Redo did not restore the compressed bytes: %v", err)
	}
	assertOriginal()

}

func TestNativeCompressionRejectsChangedOriginal(t *testing.T) {
	if !service.LightboxExportSupported() {
		t.Skip("confined staging requires Linux or Windows")
	}
	desktop, dispatcher, tester, fixture := openInspectorCompressionFixture(t)
	state := openPhotoCompression(t, desktop, dispatcher, tester, fixture, "copy")
	path := filepath.Join(fixture.path, "a.png")
	writePNG(t, path, color.RGBA{R: 240, A: 255})
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	clickDrawerPaletteControl(t, tester, "Compress")
	awaitPhotoCompression(t, dispatcher, tester, state)
	assertUnifiedActionFailure(t, desktop, tester, compressionFailureTitle,
		"0 compressed, 1 failed. Check FFmpeg, the original files, and available space.")
	if state.notice != "" {
		t.Fatalf("changed source was duplicated in legacy feedback: %q", state.notice)
	}
	if current, err := os.ReadFile(path); err != nil || !bytes.Equal(current, original) {
		t.Fatalf("compression changed the external original: %v", err)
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

func TestNativeCompressionReplacesRepresentationAndKeepsAsset(t *testing.T) {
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
	read := func(path string) []byte {
		t.Helper()
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	openPhotoCompression(t, desktop, dispatcher, tester, fixture, "replace")
	clickDrawerPaletteControl(t, tester, "Close operation")
	if !bytes.Equal(read(originalPath), original) {
		t.Fatal("closing the replacement dialog changed the original")
	}
	state := openPhotoCompression(t, desktop, dispatcher, tester, fixture, "replace")
	button, ok := tester.AccessByRole(ui.RoleButton, "Replace original")
	if !ok || button.Disabled {
		t.Fatalf("explicit replacement action unavailable: %q", tester.Texts())
	}
	tester.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	tester.Frame()
	if state.commandID == 0 {
		t.Fatalf("explicit replacement action did not start: %q", tester.Texts())
	}
	awaitPhotoCompression(t, dispatcher, tester, state)

	replaced := rowForName(desktop.workspace.Assets, "a.webp")
	if state.notice != "1 compressed" || replaced.ID != id || !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{id}) ||
		replaced.Placed != initial.Placed || replaced.SourceFingerprint == "" {
		t.Fatalf("replacement did not retain the original identity: %+v; status=%q", replaced, state.notice)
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

func TestVideoCompressionServicePreservesBothStreams(t *testing.T) {
	testInspectorVideoCompression(t, false)
}

func TestVideoCompressionServiceReplacementCanBeUndone(t *testing.T) {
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
	desktop, _, tester := openArchivedAssetBrowser(t, fixture.path)
	asset := rowForName(desktop.workspace.Assets, "clip.mp4")
	if asset.ID == 0 {
		t.Fatal("video was not registered")
	}
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(asset.ID, asset.FileName))
	expectWorkspaceActionAvailability(t, desktop, tester, "Compress selected assets", false)
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("FFprobe is required to verify the encoded streams")
	}
	ids, err := service.CompressInspectorMedia(t.Context(), fixture.path, asset, service.MediaTranscodeRequest{TargetExt: ".mp4"}, replace)
	if err != nil || len(ids) != 1 || (ids[0] == asset.ID) != replace {
		t.Fatalf("wrong video compression identity: %v, %v", ids, err)
	}
	result, err := (&service.ImageService{}).GetImage(fixture.path, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	inspect := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "stream=codec_name",
		"-of", "default=noprint_wrappers=1:nokey=1", result.FilePath)
	if out, err := inspect.CombinedOutput(); err != nil || !slices.Equal(strings.Fields(string(out)), []string{"h264", "aac"}) {
		t.Fatalf("video did not retain both streams: %s %v", out, err)
	}
	if replace {
		if result, err := (&service.UndoService{}).Undo(fixture.path); err != nil || !result.Applied {
			t.Fatalf("Undo replacement: %+v %v", result, err)
		}
	}
	if body, err := os.ReadFile(source); err != nil || !bytes.Equal(body, original) {
		t.Fatalf("copy or replacement history changed the original video: %v", err)
	}
}

func openPhotoCompression(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, fixture nativeArrangeFixture, mode string) *assetCompressionDialog {
	t.Helper()
	settings := &service.SettingsService{}
	for key, value := range map[string]string{"mode": mode, "format": "webp"} {
		if err := settings.Set(fixture.path, assetCompressionSettingsPrefix+key, value); err != nil {
			t.Fatal(err)
		}
	}
	if !d.drawerAssetsVisibleOnUI() {
		openCatalogDrawer(t, tester)
	}
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["a.png"], "a.png"))
	runWorkspaceCommand(t, d, tester, "compress-selection")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetCompression != nil && d.assetCompression.loading }, nil, "compression options")
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Compress images"); !ok || d.assetCompression == nil || d.assetCompression.options.replace() != (mode == "replace") {
		t.Fatalf("wrong mounted compression options for %s: %q", mode, tester.Texts())
	}
	return d.assetCompression
}

func awaitPhotoCompression(t *testing.T, dispatcher *queuedDispatcher, tester *ui.Tester, state *assetCompressionDialog) {
	t.Helper()
	awaitRepositoryPhase(t, dispatcher, func() bool { return state.loading || state.commandID != 0 }, nil, "compression results")
	tester.Frame()
}
