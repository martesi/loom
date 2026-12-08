package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

type zoomJourneySnapshot struct {
	placements    map[int64]zoomJourneyPlacement
	relationships []service.RelationshipInfo
}

type zoomJourneyPlacement struct {
	placed bool
	x      float64
	y      float64
	w      float64
	h      float64
}

type zoomJourneyCanvas struct {
	originX   float32
	originY   float32
	originSet bool
}

func createZoomJourneyRepository(t *testing.T) (string, int64) {
	t.Helper()
	repositoryPath := filepath.Join(t.TempDir(), "Native Zoom Fixture")
	if err := os.MkdirAll(repositoryPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(repositoryPath, "placed.png"), color.RGBA{R: 180, G: 90, B: 60, A: 255})
	writePNG(t, filepath.Join(repositoryPath, "related.png"), color.RGBA{R: 40, G: 100, B: 160, A: 255})
	repo, err := store.Bootstrap(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	var placedID, relatedID int64
	for _, image := range images {
		switch filepath.Base(image.FilePath) {
		case "placed.png":
			placedID = image.ID
		case "related.png":
			relatedID = image.ID
		}
	}
	if placedID == 0 || relatedID == 0 {
		_ = repo.Close()
		t.Fatalf("fixture image IDs: placed=%d related=%d", placedID, relatedID)
	}
	if err := repo.SetCanvasPosition(placedID, 40, 35); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.SetCanvasSize(placedID, 252.25, 164.75); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if _, err := repo.LinkSource(placedID, relatedID); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	repositoryPath = repo.Path
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return repositoryPath, placedID
}

func clickAndAwaitZoom(
	t *testing.T,
	desktop *Desktop,
	dispatcher *queuedDispatcher,
	tester *ui.Tester,
	serviceAPI *service.ImageService,
	canvas *zoomJourneyCanvas,
	placedID int64,
	name, label string,
	factor, canvasX, canvasY float64,
) service.Viewport {
	t.Helper()
	current := desktop.workspace.Viewport
	want := zoomJourneyNext(current, factor)
	if err := tester.Click(label); err != nil {
		t.Fatalf("click %s native zoom button: %v; texts=%q", name, err, tester.Texts())
	}
	tester.Frame()
	canvas.assert(t, desktop, tester, placedID, canvasX, canvasY, want)
	awaitCurrentCamera(t, desktop, dispatcher, tester, serviceAPI, want)
	return want
}

func zoomJourneyNext(current service.Viewport, factor float64) service.Viewport {
	current.Zoom = math.Max(0.05, math.Min(4, current.Zoom*factor))
	return current
}

func awaitCurrentCamera(
	t *testing.T,
	desktop *Desktop,
	dispatcher *queuedDispatcher,
	tester *ui.Tester,
	serviceAPI *service.ImageService,
	want service.Viewport,
) {
	t.Helper()
	id := desktop.cameraCommandID
	if id == 0 {
		t.Fatal("native zoom did not enqueue a viewport save")
	}
	awaitCommand(t, desktop.owner, id)
	awaitCameraStatus(t, desktop, dispatcher, tester, "Camera saved.")
	if got := getStoredZoomViewport(t, serviceAPI, desktop.workspace.Repository.Path); got != want {
		t.Fatalf("accepted full viewport in SQLite = %#v, want %#v", got, want)
	}
}

func (canvas *zoomJourneyCanvas) assert(
	t *testing.T,
	desktop *Desktop,
	tester *ui.Tester,
	placedID int64,
	canvasX, canvasY float64,
	want service.Viewport,
) {
	t.Helper()
	if desktop.workspace == nil || desktop.workspace.Viewport != want {
		t.Fatalf("native workspace viewport = %#v, want full viewport %#v", desktop.workspace, want)
	}
	stored := findCanvasImage(t, desktop.workspace.Canvas, placedID)
	if !stored.Placed || stored.CanvasX != canvasX || stored.CanvasY != canvasY {
		t.Fatalf("camera movement changed stored placement = %#v, want (%g, %g)", stored, canvasX, canvasY)
	}
	if !tester.HasText(fmt.Sprintf("Canvas · 2 visible · 1 relationships · camera %.2f×", want.Zoom)) {
		t.Fatalf("native camera zoom label does not match %.2f: %q", want.Zoom, tester.Texts())
	}
	label := fmt.Sprintf("placed.png · %d", placedID)
	card, found := tester.AccessByRole(ui.RoleButton, label)
	if !found || card.Bounds.W <= 0 || card.Bounds.H <= 0 {
		t.Fatalf("placed canvas card is not present in Tester accessibility bounds: card=%#v found=%t", card, found)
	}
	wantWidth, wantHeight := float32(252.25*want.Zoom), float32(164.75*want.Zoom)
	if math.Abs(float64(card.Bounds.W-wantWidth)) > 0.01 || math.Abs(float64(card.Bounds.H-wantHeight)) > 0.01 {
		t.Fatalf("placed canvas card bounds size = %.2f×%.2f, want stored size × zoom %.2f×%.2f at %.2f×: %#v",
			card.Bounds.W, card.Bounds.H, wantWidth, wantHeight, want.Zoom, card.Bounds)
	}
	host := committedCanvasBounds(t, tester)
	layoutWidth := workspaceCanvasLayoutWidth(desktop.workspace, float64(host.W)/want.Zoom)
	displayed := displayedCanvasBoxesForMode(
		desktop.workspace.Canvas.Images, desktop.workspace.Canvas.Relationships,
		desktop.workspace.Mode, want, layoutWidth, workspaceCanvasGroupSpacing(desktop.workspace),
	)
	var projected *displayedCanvasBox
	for index := range displayed {
		if displayed[index].item.ID == placedID {
			projected = &displayed[index]
			break
		}
	}
	if projected == nil {
		t.Fatalf("placed image %d is missing from the displayed View projection: %#v", placedID, displayed)
	}
	localX := projected.bounds.X
	localY := projected.bounds.Y
	// MyGo exposes the card bounds but not the canvas-host bounds. Measure the
	// initial origin and verify relative card movement, not absolute host position.
	if !canvas.originSet {
		canvas.originX = card.Bounds.X - localX
		canvas.originY = card.Bounds.Y - localY
		canvas.originSet = true
	}
	wantX := canvas.originX + localX
	wantY := canvas.originY + localY
	if math.Abs(float64(card.Bounds.X-wantX)) > 0.01 || math.Abs(float64(card.Bounds.Y-wantY)) > 0.01 {
		t.Fatalf("native canvas card bounds = %#v; want position (%.2f, %.2f) using measured canvas origin and full viewport %#v",
			card.Bounds, wantX, wantY, want)
	}
}

func queueRapidZoomInputs(
	t *testing.T,
	desktop *Desktop,
	tester *ui.Tester,
	canvas *zoomJourneyCanvas,
	placedID int64,
	current service.Viewport,
) (uint64, uint64, uint64, <-chan struct{}, func(), func()) {
	t.Helper()
	firstWant := zoomJourneyNext(current, 1.2)
	intermediateWant := zoomJourneyNext(firstWant, 1.2)
	finalWant := zoomJourneyNext(intermediateWant, 1/1.2)
	if firstWant == finalWant {
		t.Fatalf("rapid sequence must distinguish its first and final viewports: first=%#v final=%#v", firstWant, finalWant)
	}
	started, releaseFirst, finalStarted, releaseFinal := installHeldZoomSaves(t, desktop, finalWant)
	if err := tester.Click("+"); err != nil {
		t.Fatalf("first rapid native zoom input: %v", err)
	}
	tester.Frame()
	firstID := desktop.cameraCommandID
	canvas.assert(t, desktop, tester, placedID, 40, 35, firstWant)
	awaitSignal(t, started, "held real rapid camera save")

	if err := tester.Click("+"); err != nil {
		t.Fatalf("intermediate rapid native zoom input: %v", err)
	}
	tester.Frame()
	intermediateID := desktop.cameraCommandID
	canvas.assert(t, desktop, tester, placedID, 40, 35, intermediateWant)

	if err := tester.Click("−"); err != nil {
		t.Fatalf("final rapid native zoom input: %v", err)
	}
	tester.Frame()
	finalID := desktop.cameraCommandID
	canvas.assert(t, desktop, tester, placedID, 40, 35, finalWant)
	if firstID == 0 || intermediateID == 0 || finalID == 0 || firstID == intermediateID || intermediateID == finalID {
		t.Fatalf("rapid zoom inputs did not each receive accepted command identities: first=%d intermediate=%d final=%d",
			firstID, intermediateID, finalID)
	}
	if latest := desktop.owner.CurrentCameraOutcome(); latest.ID != finalID || latest.Camera != finalWant {
		t.Fatalf("camera owner did not retain the final full rapid viewport: got=%#v want id=%d camera=%#v", latest, finalID, finalWant)
	}
	return firstID, intermediateID, finalID, finalStarted, releaseFirst, releaseFinal
}

func installHeldZoomSaves(
	t *testing.T,
	desktop *Desktop,
	finalViewport service.Viewport,
) (<-chan struct{}, func(), <-chan struct{}, func()) {
	t.Helper()
	firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
	finalStarted, releaseFinal := make(chan struct{}), make(chan struct{})
	var firstOnce, finalOnce sync.Once
	var releaseFirstOnce, releaseFinalOnce sync.Once
	releaseFirstGate := func() { releaseFirstOnce.Do(func() { close(releaseFirst) }) }
	releaseFinalGate := func() { releaseFinalOnce.Do(func() { close(releaseFinal) }) }
	t.Cleanup(releaseFirstGate)
	t.Cleanup(releaseFinalGate)
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			firstOnce.Do(func() {
				close(firstStarted)
				<-releaseFirst
			})
			if command.camera == finalViewport {
				finalOnce.Do(func() {
					close(finalStarted)
					<-releaseFinal
				})
			}
		}
		return realExecute(command)
	})
	return firstStarted, releaseFirstGate, finalStarted, releaseFinalGate
}

func installHeldZoomSave(t *testing.T, desktop *Desktop) (<-chan struct{}, func()) {
	t.Helper()
	started, release := make(chan struct{}), make(chan struct{})
	var startedOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			startedOnce.Do(func() {
				close(started)
				<-release
			})
		}
		return realExecute(command)
	})
	return started, func() { releaseOnce.Do(func() { close(release) }) }
}

func getStoredZoomViewport(t *testing.T, serviceAPI *service.ImageService, repositoryPath string) service.Viewport {
	t.Helper()
	got, err := serviceAPI.GetViewport(repositoryPath)
	if err != nil || got == nil {
		t.Fatalf("read full persisted viewport: %#v, %v", got, err)
	}
	return *got
}

func snapshotZoomJourney(t *testing.T, repositoryPath string) zoomJourneySnapshot {
	t.Helper()
	canvas, err := (&service.ImageService{}).LoadCanvas(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := zoomJourneySnapshot{
		placements:    make(map[int64]zoomJourneyPlacement, len(canvas.Images)),
		relationships: append([]service.RelationshipInfo(nil), canvas.Relationships...),
	}
	for _, image := range canvas.Images {
		snapshot.placements[image.ID] = zoomJourneyPlacement{
			placed: image.Placed, x: image.CanvasX, y: image.CanvasY,
			w: image.CanvasW, h: image.CanvasH,
		}
	}
	return snapshot
}

func assertZoomJourneyUnchanged(t *testing.T, repositoryPath string, want zoomJourneySnapshot) {
	t.Helper()
	got := snapshotZoomJourney(t, repositoryPath)
	if len(got.placements) != len(want.placements) || len(got.relationships) != len(want.relationships) {
		t.Fatalf("zoom changed fixture placement or relationship counts: got=%#v want=%#v", got, want)
	}
	for id, placement := range want.placements {
		if got.placements[id] != placement {
			t.Fatalf("zoom changed image %d placement: got=%#v want=%#v", id, got.placements[id], placement)
		}
	}
	if !reflect.DeepEqual(got.relationships, want.relationships) {
		t.Fatalf("zoom changed relationship rows: got=%#v want=%#v", got.relationships, want.relationships)
	}
}
