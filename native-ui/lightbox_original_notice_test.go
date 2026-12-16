package nativeui

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestLightboxOriginalFailureKeepsPreviewAndReportsOnlyCurrentRequest(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("native disk previews require Linux or Windows")
	}
	isolateConfigDir(t)
	t.Setenv("PATH", t.TempDir())
	root := t.TempDir()
	const fallbackName = "fallback.png"
	const failedName = "private-unreadable.png"
	writeColdFixturePNG(t, filepath.Join(root, fallbackName))
	if err := os.Truncate(filepath.Join(root, fallbackName), 9<<20); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, failedName), []byte("not a PNG"), 0600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(root)
	if err != nil {
		t.Fatal(err)
	}
	root = repo.Path
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if filepath.Base(row.FilePath) == fallbackName {
			seedPreviewCache(t, root, row, previewTier)
		}
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	records := &lightboxNoticeTestLog{}
	old := log.Writer()
	log.SetOutput(records)
	t.Cleanup(func() { log.SetOutput(old) })
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	tester := ui.NewTester(d.View, 1200, 800)
	d.openRepository(root)
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()
	fallbackRow := rowForName(d.workspace.Assets, fallbackName)
	failedRow := rowForName(d.workspace.Assets, failedName)
	open := func(id int64) *lightboxState {
		t.Helper()
		openFolderPreviewForID(t, d, dispatcher, tester, id)
		s := d.lightbox
		awaitRepositoryPhase(t, dispatcher, func() bool { return s.status == "Loading preview…" }, tester.Frame, "Lightbox result")
		tester.Frame()
		return s
	}
	closePreview := func() {
		t.Helper()
		tester.Key(0, ui.KeyEscape)
		tester.Advance(240 * time.Millisecond)
		tester.Frame()
		if d.lightbox != nil {
			t.Fatal("Escape did not close the preview")
		}
	}

	s := open(fallbackRow.ID)
	alert, shown := tester.AccessByRole(ui.RoleAlert, lightboxOriginalErrorTitle)
	if s.bitmap == nil || !shown || !strings.Contains(alert.Description, "file-size limit") ||
		!strings.Contains(alert.Description, "Showing a preview instead") {
		t.Fatalf("fallback pixels or actionable alert missing: %q", tester.Texts())
	}
	tester.Advance(200 * time.Millisecond)
	tester.Frame()
	writeScreenshot(t, "lightbox-original-failure-1200x800", tester.Image())
	tester.Resize(680, 480)
	tester.Frame()
	tester.Advance(200 * time.Millisecond)
	tester.Frame()
	writeScreenshot(t, "lightbox-original-failure-680x480", tester.Image())
	stale, _, _, _ := d.lightboxPreview.current()
	if err := tester.Focus("Dismiss notification"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Advance(240 * time.Millisecond)
	tester.Frame()
	if d.lightbox != s || s.originalNotice != "" || !tester.Focused("Close preview") {
		t.Fatal("Escape on the alert did not dismiss only the alert and restore focus")
	}

	closePreview()
	// Use a deterministic recent notice timestamp, independent of runner frame timing.
	d.lastLightboxFailure.when = time.Now()
	s = open(fallbackRow.ID)
	if s.bitmap == nil || s.originalNotice != "" {
		t.Fatal("immediate repeat lost fallback pixels or duplicated the notice")
	}

	closePreview()
	s = open(failedRow.ID)
	if s.bitmap != nil || s.originalNotice == "" || strings.Contains(s.originalNotice, "Showing a preview") {
		t.Fatal("complete failure claimed fallback pixels or did not report the failure")
	}
	failure := s.originalNotice
	d.runOnUI(func() {
		d.applyLightboxPreviewOnUI(stale, service.PreviewResult{OriginalIssue: service.LightboxOriginalPermission}, os.ErrPermission, previewViewFailed)
		current, _, _, _ := d.lightboxPreview.current()
		d.applyLightboxPreviewOnUI(current, service.PreviewResult{Outcome: service.PreviewCanceled}, context.Canceled, previewViewIdle)
	})
	if s.originalNotice != failure {
		t.Fatal("stale or canceled completion replaced the selected failure")
	}

	logged := records.String()
	if strings.Count(logged, "native lightbox original failed") != 2 ||
		!strings.Contains(logged, "reason=byte_limit fallback=true") || !strings.Contains(logged, "reason=decode fallback=false") ||
		strings.Contains(logged, root) || strings.Contains(logged, failedName) {
		t.Fatalf("unexpected safe Lightbox diagnostics: %s", logged)
	}
}

type lightboxNoticeTestLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lightboxNoticeTestLog) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(b)
}

func (l *lightboxNoticeTestLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
