package nativeui

import (
	"context"
	"fmt"
	"image"
	"image/png"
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
	large, err := os.Create(filepath.Join(root, fallbackName))
	if err != nil {
		t.Fatal(err)
	}
	encodeErr := png.Encode(large, image.NewGray(image.Rect(0, 0, 5120, 5120)))
	closeErr := large.Close()
	if encodeErr != nil || closeErr != nil {
		t.Fatalf("encode over-budget PNG: %v / %v", encodeErr, closeErr)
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
	var completion service.PreviewResult
	d.lightboxPreview = newDesktopPreviewWithPresentation(d, func(identity previewIdentity, result service.PreviewResult, err error, state previewViewKind) {
		completion = result
		d.applyLightboxPreviewOnUI(identity, result, err, state)
	}, false)
	tester := ui.NewTester(d.View, 1200, 800)
	d.openRepository(root)
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()
	tester.UseScreenReader()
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
	if s.bitmap == nil || !shown || !strings.Contains(alert.Description, "image memory budget") ||
		!strings.Contains(alert.Description, "Showing a thumbnail.") {
		t.Fatalf("fallback pixels or actionable alert missing: %q", tester.Texts())
	}
	if err := tester.Click("Show info panel"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for _, size := range []struct {
		w, h float32
		name string
	}{{1200, 800, "1200x800"}, {680, 480, "680x480"}} {
		tester.Resize(size.w, size.h)
		tester.Frame()
		tester.Advance(200 * time.Millisecond)
		tester.Frame()
		alert, visible := tester.AccessByRole(ui.RoleGroup, "Action failure")
		badge, marked := tester.AccessByRole(ui.RoleStatus, "Thumbnail only")
		stage, mounted := tester.AccessByRole(ui.RoleRegion, "Preview image")
		if !visible || alert.Bounds.W != 328 || !marked || !mounted || alert.Bounds.Intersect(badge.Bounds).W > 0 && alert.Bounds.Intersect(badge.Bounds).H > 0 ||
			alert.Bounds.X+alert.Bounds.W > stage.Bounds.X+stage.Bounds.W-15 ||
			badge.Bounds.X+badge.Bounds.W > stage.Bounds.X+stage.Bounds.W {
			t.Fatalf("badge and alert overlap or leave their stage at %s: %+v / %+v / %+v", size.name, badge.Bounds, alert.Bounds, stage.Bounds)
		}
		writeScreenshot(t, "lightbox-original-failure-"+size.name, tester.Image())
	}
	if speech := tester.Alerts(); len(speech) != 1 || !strings.Contains(speech[0], lightboxOriginalErrorTitle) ||
		!strings.Contains(speech[0], "image memory budget") || strings.Contains(speech[0], "Dismiss notification") {
		t.Fatalf("screen reader must announce just the current error once: %q", speech)
	}
	stale, _, _, _ := d.lightboxPreview.current()
	if err := tester.Focus("Dismiss notification"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Advance(240 * time.Millisecond)
	tester.Frame()
	_, badge := tester.AccessByRole(ui.RoleStatus, "Thumbnail only")
	if d.lightbox != s || s.originalNotice != "" || !tester.Focused("Close preview") || !badge {
		t.Fatal("Escape on the alert did not preserve the badge, dismiss only the alert, and restore focus")
	}

	d.runOnUI(func() { d.applyLightboxPreviewOnUI(stale, completion, nil, previewViewReady) })
	tester.Frame()
	if s.originalNotice != "" || len(tester.Alerts()) != 0 {
		t.Fatal("duplicate completion revived a dismissed notification")
	}

	closePreview()
	s = open(fallbackRow.ID)
	reopened, _, _, _ := d.lightboxPreview.current()
	alert, shown = tester.AccessByRole(ui.RoleAlert, lightboxOriginalErrorTitle)
	speech := tester.Alerts()
	if stale.requestID == reopened.requestID || s.bitmap == nil || !shown ||
		!strings.Contains(alert.Description, "image memory budget") || len(speech) != 1 ||
		!strings.Contains(speech[0], lightboxOriginalErrorTitle) {
		t.Fatalf("a new attempt must show fallback pixels and announce once: old=%d new=%d, %q", stale.requestID, reopened.requestID, speech)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.lightbox != s || s.originalNotice != "" {
		t.Fatal("Escape on the reopened image did not dismiss only its notification")
	}
	closePreview()
	s = open(failedRow.ID)
	_, totalAlert := tester.AccessByRole(ui.RoleAlert, lightboxOpenErrorTitle)
	if s.bitmap != nil || !totalAlert || !tester.HasText("Preview unavailable") || strings.Contains(s.originalNotice, "Showing a thumbnail") {
		t.Fatal("complete failure claimed fallback pixels or omitted the unavailable state and distinct alert")
	}
	tester.Advance(200 * time.Millisecond)
	tester.Frame()
	writeScreenshot(t, "lightbox-total-failure-680x480", tester.Image())
	if speech := tester.Alerts(); len(speech) != 1 || !strings.Contains(speech[0], lightboxOpenErrorTitle) {
		t.Fatalf("screen reader must announce the complete failure once: %q", speech)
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
	if err := tester.Focus("Hide info panel"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.lightbox != s || s.originalNotice != "" || !tester.Focused("Hide info panel") || !tester.HasText("Preview unavailable") {
		t.Fatal("Escape outside the alert lost focus or the permanent unavailable state")
	}
	closePreview()

	logged := records.String()
	if strings.Count(logged, "native lightbox original failed") != 3 ||
		strings.Count(logged, "reason=decoded_memory_budget fallback=true") != 2 ||
		strings.Count(logged, "reason=decode fallback=false") != 1 ||
		strings.Count(logged, "stage=original_decode decoder=png cause=decoded_memory_budget width=5120 height=5120 pixel_limit=25165824 returned_error=none") != 2 ||
		strings.Count(logged, "stage=original_decode decoder=png cause=decoder_rejected returned_error=executable_missing") != 1 ||
		strings.Contains(logged, root) || strings.Contains(logged, failedName) {
		t.Fatalf("unexpected safe Lightbox diagnostics: %s", logged)
	}
	for _, req := range []previewIdentity{stale, reopened} {
		line := fmt.Sprintf("native lightbox original failed request_id=%d version=%d image_id=%d", req.requestID, req.version, req.imageID)
		if strings.Count(logged, line) != 1 {
			t.Fatalf("request %d did not have exactly one trace", req.requestID)
		}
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
