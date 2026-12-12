package nativeui

import (
	"bytes"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeLightboxSavesOriginalAndRejectsStaleDialog(t *testing.T) {
	if !service.LightboxExportSupported() {
		t.Skip("publishing from a held file requires Linux or Windows")
	}
	fixture := seedNativeArchiveFixture(t)
	d := NewDesktop(nil)
	dispatch := newQueuedDispatcher()
	d.attachDispatcher(dispatch)
	t.Cleanup(func() { closeDesktopAndWait(t, d) })
	d.preview.openSession = openCachedOnlyPreviewSession
	d.lightboxPreview = newDesktopPreviewWithPresentation(d, d.applyLightboxPreviewOnUI, false)
	d.lightboxPreview.openSession = openCachedOnlyPreviewSession
	d.openRepository(fixture.path)
	awaitDesktopLoad(t, d, dispatch)
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	tester.Frame()
	chosenDir := t.TempDir()
	dest := filepath.Join(chosenDir, "saved.png")
	call := 0
	var next func() string
	d.lightboxSavePicker = func(name string) (string, error) {
		call++
		if name != "a.png" {
			t.Fatalf("Save did not suggest the current original filename: %q", name)
		}
		return next(), nil
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	openFolderPreviewForID(t, d, dispatch, tester, fixture.ids["a.png"])
	state := d.lightbox
	if state == nil || state.bitmap != nil {
		t.Fatal("fixture must begin with a real, uncached Lightbox slide")
	}
	before := countNativeArrangeHistory(t, fixture.path)
	next = func() string { return dest }
	click("Download")
	awaitRepositoryPhase(t, dispatch, func() bool { return state.export != nil }, tester.Frame, "Lightbox export")
	if !tester.HasText("Original saved.") || call != 1 {
		t.Fatalf("Save did not finish: picker=%d, texts=%q", call, tester.Texts())
	}
	want, err := os.ReadFile(filepath.Join(fixture.path, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("saved bytes differ from original: %v", err)
	}
	if _, err := png.DecodeConfig(bytes.NewReader(got)); err != nil {
		t.Fatalf("saved file has the wrong format: %v", err)
	}
	// Give the save dialog an existing filename. Existing bytes must survive.
	click("Download")
	awaitRepositoryPhase(t, dispatch, func() bool { return state.export != nil }, tester.Frame, "existing output refusal")
	if current, err := os.ReadFile(dest); err != nil || !bytes.Equal(current, want) ||
		!tester.HasText("A file with that name already exists. Choose another name.") {
		t.Fatalf("Save clobbered existing output or omitted collision feedback: %v, texts=%q", err, tester.Texts())
	}
	next = func() string { return "" }
	click("Download")
	if state.export != nil || d.lightboxSavePending || call != 3 {
		t.Fatal("cancel kept an export active")
	}
	visible, ok := state.asset(fixture.ids["a.png"])
	if !ok || visible.SourceFingerprint == "" {
		t.Fatal("fixture did not display a verified original")
	}
	next = func() string {
		// A different client can rescan new bytes at the same catalog path.
		writePNG(t, visible.FilePath, color.RGBA{R: 255, B: 100, A: 255})
		if _, err := (&service.ImageService{}).RescanRepositoryContext(t.Context(), fixture.path); err != nil {
			t.Fatal(err)
		}
		repo, err := store.OpenReadOnly(t.Context(), fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		defer repo.Close()
		live, err := repo.GetImageByID(visible.ID)
		if err != nil || live.FilePath != visible.FilePath || live.SourceRevision <= visible.SourceRevision ||
			live.SourceFingerprint == visible.SourceFingerprint {
			t.Fatalf("rescan did not replace the bytes at the same asset/path: %+v / %v", live, err)
		}
		return filepath.Join(chosenDir, "changed-original.png")
	}
	click("Download")
	awaitRepositoryPhase(t, dispatch, func() bool { return state.export != nil }, tester.Frame, "same-path revision refusal")
	if call != 4 || d.lightbox != state || state.position.id != visible.ID ||
		!tester.HasText("The original changed or is unavailable.") {
		t.Fatalf("Save did not refuse a changed original in the same slide: picker=%d, texts=%q", call, tester.Texts())
	}
	next = func() string {
		// MyGo can dispatch UI events while a platform dialog is open.
		d.runOnUI(func() { d.stepLightboxOnUI(1) })
		return filepath.Join(chosenDir, "stale.png")
	}
	click("Download")
	if state.position.id != fixture.ids["b.png"] || state.export != nil || d.lightboxSavePending || call != 5 {
		t.Fatal("the stale save did not yield to the new slide")
	}
	if files, err := os.ReadDir(chosenDir); err != nil || len(files) != 1 || files[0].Name() != "saved.png" {
		t.Fatalf("stale/canceled save left output or stage entries: %v / %v", files, err)
	}
	if cached, err := os.ReadDir(filepath.Join(fixture.path, ".loom", "thumbs")); err != nil || len(cached) != 0 ||
		countNativeArrangeHistory(t, fixture.path) != before {
		t.Fatalf("export changed the preview cache or history: %v / %v", cached, err)
	}
}

func TestNativeLightboxSaveUnavailableOnUnsupportedHost(t *testing.T) {
	if service.LightboxExportSupported() {
		t.Skip("requires a host without held-file publication")
	}
	fixture := seedNativeArchiveFixture(t)
	d, dispatch, tester := openArchivedAssetBrowser(t, fixture.path)
	if windowLightboxSavePicker(nil) != nil {
		t.Fatal("the unsupported window adapter exposed a native save dialog")
	}
	d.lightboxSavePicker = func(string) (string, error) {
		t.Fatal("unsupported Save reached a dialog")
		return "", nil
	}
	openFolderPreviewForID(t, d, dispatch, tester, fixture.ids["a.png"])
	tester.Frame()
	button, found := tester.AccessByRole(ui.RoleButton, "Download")
	if !found || !button.Disabled || !tester.HasText("Saving originals is unavailable on this platform.") {
		t.Fatalf("unsupported Lightbox did not explain the disabled action: %q", tester.Texts())
	}
	d.runOnUI(func() { d.saveLightboxOriginalOnUI(d.lightbox) })
	if d.lightbox.export != nil || d.lightboxSavePending {
		t.Fatal("a direct call admitted unsupported export work")
	}
}
