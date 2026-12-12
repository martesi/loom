package nativeui

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type cameraNoticeObservation struct {
	beforeSlot currentCommandOutcome
	afterSlot  currentCommandOutcome
	beforeID   uint64
	afterID    uint64
}

type cameraNoticeObservations struct {
	mu       sync.Mutex
	items    []cameraNoticeObservation
	wake     chan struct{}
	overflow bool
}

func newCameraNoticeObservations() *cameraNoticeObservations {
	return &cameraNoticeObservations{wake: make(chan struct{}, 1)}
}

func (o *cameraNoticeObservations) record(observation cameraNoticeObservation) {
	o.mu.Lock()
	if len(o.items) == 32 {
		o.overflow = true
	} else {
		o.items = append(o.items, observation)
	}
	o.mu.Unlock()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *cameraNoticeObservations) take() ([]cameraNoticeObservation, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	items := o.items
	o.items = nil
	return items, o.overflow
}

func TestOlderCameraFailureDoesNotHideNewerQueueRejectionAndQueueRecovers(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "camera repository")
	repo := bootstrapCameraTestRepo(t, repositoryPath)
	repositoryPath = repo.Path
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	serviceAPI := &service.ImageService{}
	previous := service.Viewport{X: 2, Y: 3, Zoom: 1.1}
	if err := serviceAPI.SetViewport(repositoryPath, previous); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() {
		if !desktop.closed {
			closeDesktopAndWait(t, desktop)
		}
	})
	desktop.openRepository(repositoryPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.page = canvasPage
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Frame()

	// Wrap only owner notifications, then pass those wrapped callbacks through
	// Desktop's real coalescing mailbox and the queued UI dispatcher.
	noticeObservations := newCameraNoticeObservations()
	dispatchOwnerNotice := desktop.owner.dispatcher()
	desktop.owner.setDispatcher(func(notice func()) {
		dispatchOwnerNotice(func() {
			beforeSlot := desktop.owner.CurrentCameraOutcome()
			desktop.stateMu.Lock()
			beforeID := desktop.cameraCommandID
			desktop.stateMu.Unlock()
			notice()
			afterSlot := desktop.owner.CurrentCameraOutcome()
			desktop.stateMu.Lock()
			afterID := desktop.cameraCommandID
			desktop.stateMu.Unlock()
			if beforeSlot.Terminal && (beforeID == 0 || beforeSlot.ID == beforeID) {
				noticeObservations.record(cameraNoticeObservation{beforeSlot, afterSlot, beforeID, afterID})
			}
		})
	})

	started, release := make(chan struct{}), make(chan struct{})
	var gateOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			gateOnce.Do(func() {
				close(started)
				<-release
			})
		}
		return realExecute(command)
	})
	desktop.changeCamera(service.Viewport{X: 200, Y: 300, Zoom: 0})
	desktop.stateMu.Lock()
	failedCameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	failedCameraDone := desktop.owner.completion(failedCameraID)
	awaitSignal(t, started, "older camera save gate")
	commandDone := make([]<-chan struct{}, 0, commandQueueLimit)
	for index := 0; index < commandQueueLimit; index++ {
		id, accepted := desktop.owner.Accept(repositoryCommand{kind: placeCommand, session: fmt.Sprintf("queue-%d", index)})
		if !accepted {
			t.Fatalf("queue accepted only %d filler commands", index)
		}
		commandDone = append(commandDone, desktop.owner.completion(id))
	}
	latest := service.Viewport{X: -80, Y: 61, Zoom: 1.7}
	desktop.changeCamera(latest)
	tester.Frame()
	if !strings.Contains(desktop.cameraStatus, "Camera not saved: save queue is unavailable.") {
		t.Fatalf("queue rejection status = %q", desktop.cameraStatus)
	}
	if !tester.HasText("Camera not saved:") {
		t.Fatalf("queue rejection was not visible: %q", tester.Texts())
	}
	if desktop.workspace == nil || desktop.workspace.Viewport != latest {
		t.Fatalf("queue-rejected latest camera input was not retained in the mounted view: %#v", desktop.workspace)
	}
	releaseOnce.Do(func() { close(release) })
	awaitCompletion(t, failedCameraDone, "older failed camera")
	if slot := desktop.owner.CurrentCameraOutcome(); slot.ID != failedCameraID || !slot.Terminal || slot.Outcome.Status != commandFailed {
		t.Fatalf("older camera failure did not reach its terminal outcome: %#v", slot)
	}
	for index, done := range commandDone {
		awaitCompletion(t, done, fmt.Sprintf("queue filler %d", index))
	}
	for index := 0; index < commandHistoryLimit+32; index++ {
		id, accepted := desktop.owner.Accept(repositoryCommand{kind: placeCommand, session: fmt.Sprintf("overflow-%d", index)})
		if !accepted {
			t.Fatalf("overflow command %d was rejected", index)
		}
		awaitCommand(t, desktop.owner, id)
	}
	if slot := desktop.owner.CurrentCameraOutcome(); slot.ID != failedCameraID || !slot.Terminal || slot.Outcome.Status != commandFailed {
		t.Fatalf("current camera slot was pruned by later commands: %#v", slot)
	}
	awaitCameraNotice(t, dispatcher, noticeObservations, failedCameraID, commandFailed, false)
	tester.Frame()
	if !strings.Contains(desktop.cameraStatus, "Camera not saved: save queue is unavailable.") {
		t.Fatalf("older failure overwrote newer queue rejection: %q", desktop.cameraStatus)
	}
	if !tester.HasText("Camera not saved: save queue is unavailable.") {
		t.Fatalf("older failure hid the newer queue rejection from the rendered Canvas: %q", tester.Texts())
	}
	if desktop.workspace == nil || desktop.workspace.Viewport != latest {
		t.Fatalf("owner notice changed the latest rejected input view: %#v", desktop.workspace)
	}
	if got, err := serviceAPI.GetViewport(repositoryPath); err != nil || got == nil || *got != previous {
		t.Fatalf("failed and rejected camera inputs changed SQLite: %#v, %v", got, err)
	}

	desktop.changeCamera(latest)
	desktop.stateMu.Lock()
	recoveredID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, recoveredID)
	if slot := desktop.owner.CurrentCameraOutcome(); slot.ID != recoveredID || !slot.Terminal ||
		slot.Outcome.Status != commandSucceeded || slot.Camera != latest || !cameraTestPathsSameFile(repositoryPath, slot.TargetPath) {
		t.Fatalf("recovered owner command did not retain the accepted full viewport and repository (%s): %#v",
			cameraTestPathDetails(repositoryPath, slot.TargetPath), slot)
	}
	awaitCameraNotice(t, dispatcher, noticeObservations, recoveredID, commandSucceeded, true)
	tester.Frame()
	got, err := serviceAPI.GetViewport(repositoryPath)
	if err != nil || got == nil || *got != latest || desktop.workspace.Viewport != latest || desktop.cameraStatus != "Camera saved." {
		t.Fatalf("camera queue did not recover: saved=%#v err=%v workspace=%#v status=%q", got, err, desktop.workspace.Viewport, desktop.cameraStatus)
	}
}

func awaitCameraNotice(t *testing.T, dispatcher *queuedDispatcher, observations *cameraNoticeObservations, id uint64, status commandStatus, acknowledged bool) {
	t.Helper()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case update := <-dispatcher.updates:
			update()
		case <-observations.wake:
		case <-timer.C:
			t.Fatalf("timed out waiting for camera owner notice: id=%d status=%s acknowledged=%t", id, status, acknowledged)
			return
		}
		items, overflow := observations.take()
		if overflow {
			t.Fatal("camera owner notice observation buffer overflowed")
		}
		for _, observation := range items {
			beforeMatches := observation.beforeSlot.ID == id && observation.beforeSlot.Terminal && observation.beforeSlot.Outcome.Status == status
			afterMatches := observation.afterSlot.ID == id && observation.afterSlot.Terminal && observation.afterSlot.Outcome.Status == status
			if beforeMatches && ((!acknowledged && observation.beforeID == 0 && observation.afterID == 0 && afterMatches) ||
				(acknowledged && observation.beforeID == id && observation.afterID == id && observation.afterSlot.ID == 0)) {
				return
			}
		}
	}
}
