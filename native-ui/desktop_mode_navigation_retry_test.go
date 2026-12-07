package nativeui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/service"
)

func TestNativeModeRetrySurvivesFailedRepositoryNavigation(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Mode Retry Failed Navigation")
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	settings := &service.SettingsService{}
	desktop.modeSettingsSet = func(path, key, value string) error {
		if key == canvasModeSetting && value == string(workspaceToolbarEdit) {
			return errors.New("injected mode setting failure")
		}
		return settings.Set(path, key, value)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	first := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if outcome, ok := desktop.owner.Outcome(first); !ok || outcome.Status != commandFailed || outcome.Mode == nil || !outcome.Mode.GeometryCommitted {
		t.Fatalf("partial mode transition = %#v found=%t", outcome, ok)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("partial transition history = %d, want %d", got, history+1)
	}
	oldGeneration := desktop.generation
	if !desktop.modeRetry.matches(fixture.path, oldGeneration, string(workspaceToolbarEdit)) {
		t.Fatalf("partial transition retry state = %#v", desktop.modeRetry)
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
	if !desktop.modeRetry.matches(fixture.path, desktop.generation, string(workspaceToolbarEdit)) {
		t.Fatalf("failed navigation did not rebind confirmed retry state: %#v generation=%d", desktop.modeRetry, desktop.generation)
	}
	desktop.modeSettingsSet = nil
	retry := clickNativeCanvasModeByKeyboard(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if outcome, ok := desktop.owner.Outcome(retry); !ok || outcome.Status != commandSucceeded || desktop.workspace.Mode != string(workspaceToolbarEdit) {
		t.Fatalf("mode retry after failed navigation = %#v found=%t mode=%q", outcome, ok, desktop.workspace.Mode)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("retry after failed navigation duplicated geometry history: got=%d want=%d", got, history+1)
	}
}
