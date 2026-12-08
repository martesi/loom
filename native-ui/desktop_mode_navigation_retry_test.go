package nativeui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeModeFailureSurvivesFailedRepositoryNavigation(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Mode Retry Failed Navigation")
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	desktop.modeSettingsSet = func(path, key, value string) error {
		if key == canvasModeSetting && value == string(workspaceToolbarEdit) {
			return errors.New("injected mode setting failure")
		}
		return nil
	}
	history := countNativeArrangeHistory(t, fixture.path)
	first := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if outcome, ok := desktop.owner.Outcome(first); !ok || outcome.Status != commandFailed || outcome.Mode == nil || outcome.Mode.GeometryCommitted {
		t.Fatalf("atomic mode transition failure = %#v found=%t", outcome, ok)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history {
		t.Fatalf("failed transition history = %d, want unchanged %d", got, history)
	}
	oldGeneration := desktop.generation
	if desktop.modeRetry != (modeGeometryRetryState{}) {
		t.Fatalf("failed atomic transition left retry state = %#v", desktop.modeRetry)
	}

	invalid := filepath.Join(t.TempDir(), "invalid-repository")
	if err := os.WriteFile(invalid, []byte("not a repository"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop.openRepositoryForSwitch(invalid)
	awaitDesktopLoad(t, desktop, dispatcher)
	if desktop.generation == oldGeneration || desktop.loading || desktop.workspace == nil || desktop.workspace.Repository.Path != fixture.path {
		t.Fatalf("failed navigation did not retain the current workspace: generation=%d loading=%t workspace=%#v", desktop.generation, desktop.loading, desktop.workspace)
	}
	if desktop.modeRetry != (modeGeometryRetryState{}) {
		t.Fatalf("failed navigation created retry state: %#v generation=%d", desktop.modeRetry, desktop.generation)
	}
	desktop.modeSettingsSet = nil
	retry := clickNativeCanvasModeByKeyboard(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if outcome, ok := desktop.owner.Outcome(retry); !ok || outcome.Status != commandSucceeded || desktop.workspace.Mode != string(workspaceToolbarEdit) {
		t.Fatalf("mode retry after failed navigation = %#v found=%t mode=%q", outcome, ok, desktop.workspace.Mode)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("retry after failed navigation history: got=%d want=%d", got, history+1)
	}
}
