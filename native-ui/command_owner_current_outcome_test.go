package nativeui

import (
	"fmt"
	"testing"

	"loom/internal/service"
)

func TestCurrentOutcomeSlotsSurviveHistoryPruningAndStaleAcknowledgement(t *testing.T) {
	owner := newRepositoryCommandOwner(func(repositoryCommand) (commandStatus, error) {
		return commandSucceeded, nil
	}, nil, nil)
	defer awaitShutdown(t, owner, "current-outcome-slots")

	firstCamera, accepted := owner.Accept(repositoryCommand{
		kind: setCameraCommand, session: "repo/A", generation: 4,
		camera: service.Viewport{X: 1, Zoom: 1},
	})
	if !accepted {
		t.Fatal("first camera was rejected")
	}
	awaitCommand(t, owner, firstCamera)
	firstNavigation, accepted := owner.Accept(repositoryCommand{
		kind: navigateCommand, session: "repo/A", generation: 5,
	})
	if !accepted {
		t.Fatal("navigation was rejected")
	}
	awaitCommand(t, owner, firstNavigation)
	newCamera, accepted := owner.Accept(repositoryCommand{
		kind: setCameraCommand, session: "repo/A", generation: 4,
		camera: service.Viewport{X: 2, Zoom: 1},
	})
	if !accepted {
		t.Fatal("replacement camera was rejected")
	}
	awaitCommand(t, owner, newCamera)

	for index := 0; index < commandHistoryLimit+32; index++ {
		id, accepted := owner.Accept(repositoryCommand{
			kind: placeCommand, session: fmt.Sprintf("history-%d", index),
		})
		if !accepted {
			t.Fatalf("history command %d was rejected", index)
		}
		awaitCommand(t, owner, id)
	}
	if _, retained := owner.Outcome(firstCamera); retained {
		t.Fatal("diagnostic history did not prune an acknowledged-old command")
	}
	cameraSlot := owner.CurrentCameraOutcome()
	navigationSlot := owner.CurrentNavigationOutcome()
	if cameraSlot.ID != newCamera || cameraSlot.Session != "repo/A" || cameraSlot.Generation != 4 || !cameraSlot.Terminal || cameraSlot.Outcome.Status != commandSucceeded {
		t.Fatalf("current camera result was pruned: %#v", cameraSlot)
	}
	if navigationSlot.ID != firstNavigation || navigationSlot.Session != "repo/A" || navigationSlot.Generation != 5 || !navigationSlot.Terminal || navigationSlot.Outcome.Status != commandSucceeded {
		t.Fatalf("current navigation result was pruned: %#v", navigationSlot)
	}

	owner.AcknowledgeCameraOutcome(firstCamera)
	if slot := owner.CurrentCameraOutcome(); slot.ID != newCamera || !slot.Terminal {
		t.Fatalf("stale camera acknowledgement cleared newer outcome: %#v", slot)
	}
	owner.AcknowledgeNavigationOutcome(firstNavigation)
	if slot := owner.CurrentNavigationOutcome(); slot.ID != 0 {
		t.Fatalf("navigation acknowledgement did not clear slot: %#v", slot)
	}
}
