package nativeui

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type promptListGate struct {
	mu        sync.Mutex
	next      int
	inFlight  int
	maxActive int
	started   chan *promptListInvocation
	calls     []*promptListInvocation
}

type promptListInvocation struct {
	number  int
	path    string
	release chan struct{}
	once    sync.Once
}

func newPromptListGate() *promptListGate {
	return &promptListGate{started: make(chan *promptListInvocation, 8)}
}

func (g *promptListGate) call(path string, list func(string) ([]service.PromptInfo, error)) ([]service.PromptInfo, error) {
	g.mu.Lock()
	g.next++
	g.inFlight++
	if g.inFlight > g.maxActive {
		g.maxActive = g.inFlight
	}
	invocation := &promptListInvocation{number: g.next, path: path, release: make(chan struct{})}
	g.calls = append(g.calls, invocation)
	g.mu.Unlock()
	g.started <- invocation
	<-invocation.release
	defer func() {
		g.mu.Lock()
		g.inFlight--
		g.mu.Unlock()
	}()
	return list(path)
}

func (invocation *promptListInvocation) unblock() {
	invocation.once.Do(func() { close(invocation.release) })
}

func (g *promptListGate) unblockAll() {
	g.mu.Lock()
	calls := append([]*promptListInvocation(nil), g.calls...)
	g.mu.Unlock()
	for _, call := range calls {
		call.unblock()
	}
}

func (g *promptListGate) maximumInFlight() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.maxActive
}

func TestPromptLibraryDismissAndReopenCoalescesInFlightLoads(t *testing.T) {
	isolateConfigDir(t)
	path, images := seedPromptLibraryRepository(t, "Prompt Library Reopen", []promptLibraryFixtureSeed{
		{name: "Reopen fixture", text: "persisted body", usage: 1},
	})
	desktop, dispatcher, tester := newPromptLibraryDesktop(t)
	gate := newPromptListGate()
	t.Cleanup(gate.unblockAll)
	realList := (&service.PromptService{}).ListPrompts
	desktop.promptLibraryList = func(path string) ([]service.PromptInfo, error) {
		return gate.call(path, realList)
	}
	openPromptLibraryRepositoryFromRecent(t, desktop, dispatcher, tester, path, "Prompt Library Reopen", images)
	openPromptLibraryFromToolbar(t, tester)
	first := awaitPromptLibraryCall(t, gate, desktop, dispatcher, tester, 1)
	if !desktop.promptLibrary.loading {
		t.Fatal("held first service call did not keep the dialog in its loading state")
	}

	// Open/close repeatedly while the non-cancellable list call is held. Each
	// reopen supersedes the prior pending request instead of starting a goroutine.
	for range 3 {
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if desktop.promptLibrary.open {
			t.Fatal("Escape did not close the in-flight prompt dialog")
		}
		openPromptLibraryFromToolbar(t, tester)
	}
	if gate.maximumInFlight() != 1 || desktop.promptLibrary.pending == nil || len(gate.started) != 0 {
		t.Fatalf("repeated dialog opens were not bounded: max=%d pending=%#v queued=%d", gate.maximumInFlight(), desktop.promptLibrary.pending, len(gate.started))
	}
	first.unblock()
	second := awaitPromptLibraryCall(t, gate, desktop, dispatcher, tester, 2)
	if len(desktop.promptLibrary.items) != 0 || !desktop.promptLibrary.loading {
		t.Fatalf("stale result from the dismissed session was published: state=%#v", desktop.promptLibrary)
	}
	second.unblock()
	awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	if len(desktop.promptLibrary.items) != 1 || desktop.promptLibrary.items[0].Name != "Reopen fixture" || desktop.promptLibrary.query != "" {
		t.Fatalf("latest reopened session did not load the real repository list: %#v", desktop.promptLibrary)
	}
	if gate.maximumInFlight() != 1 {
		t.Fatalf("prompt list service concurrency = %d, want at most 1", gate.maximumInFlight())
	}
}

func TestPromptLibraryRetrySupersedesRepeatedPendingRetries(t *testing.T) {
	isolateConfigDir(t)
	path, images := seedPromptLibraryRepository(t, "Prompt Library Retry", []promptLibraryFixtureSeed{
		{name: "Retry fixture", text: "real service result", negative: "keep this", usage: 2},
	})
	desktop, dispatcher, tester := newPromptLibraryDesktop(t)
	gate := newPromptListGate()
	t.Cleanup(gate.unblockAll)
	realList := (&service.PromptService{}).ListPrompts
	var attemptsMu sync.Mutex
	attempts := 0
	desktop.promptLibraryList = func(path string) ([]service.PromptInfo, error) {
		attemptsMu.Lock()
		attempts++
		attempt := attempts
		attemptsMu.Unlock()
		if attempt == 1 {
			return nil, errors.New("injected prompt list failure")
		}
		return gate.call(path, realList)
	}
	openPromptLibraryRepositoryFromRecent(t, desktop, dispatcher, tester, path, "Prompt Library Retry", images)
	openPromptLibraryFromToolbar(t, tester)
	pumpPromptLibraryUI(t, desktop, dispatcher, tester, func() bool {
		return !desktop.promptLibrary.loading && desktop.promptLibrary.errorText != ""
	}, "injected list failure")
	if !tester.HasText("injected prompt list failure") || !tester.HasText("Retry") {
		t.Fatalf("service failure did not expose the retry state: %q", tester.Texts())
	}
	if err := tester.Click("Retry"); err != nil {
		t.Fatalf("retry prompt list: %v", err)
	}
	firstRetry := awaitPromptLibraryCall(t, gate, desktop, dispatcher, tester, 1)
	// A retry event already queued before its loading frame is painted must be
	// latest-wins and must not start another non-cancellable service call.
	desktop.runOnUI(func() {
		for range 5 {
			desktop.retryPromptLibraryOnUI()
		}
	})
	if gate.maximumInFlight() != 1 || desktop.promptLibrary.pending == nil {
		t.Fatalf("repeated retries exceeded the bounded slot: max=%d pending=%#v", gate.maximumInFlight(), desktop.promptLibrary.pending)
	}
	firstRetry.unblock()
	secondRetry := awaitPromptLibraryCall(t, gate, desktop, dispatcher, tester, 2)
	if len(desktop.promptLibrary.items) != 0 || !desktop.promptLibrary.loading || desktop.promptLibrary.errorText != "" {
		t.Fatalf("superseded retry published stale state: %#v", desktop.promptLibrary)
	}
	secondRetry.unblock()
	awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	attemptsMu.Lock()
	finalAttempts := attempts
	attemptsMu.Unlock()
	if finalAttempts != 3 || len(desktop.promptLibrary.items) != 1 || desktop.promptLibrary.items[0].Text != "real service result" || desktop.promptLibrary.items[0].UsageCount != 2 {
		t.Fatalf("retry did not settle on the actual service result: attempts=%d state=%#v", finalAttempts, desktop.promptLibrary)
	}
	if gate.maximumInFlight() != 1 {
		t.Fatalf("prompt list service concurrency = %d, want at most 1", gate.maximumInFlight())
	}
}

func TestPromptLibraryRepositorySwitchFencesOldRepositoryResult(t *testing.T) {
	isolateConfigDir(t)
	firstPath, firstImages := seedPromptLibraryRepository(t, "Prompt Library First", []promptLibraryFixtureSeed{
		{name: "First repository prompt", text: "first body", usage: 1},
	})
	secondPath, _ := seedPromptLibraryRepository(t, "Prompt Library Second", []promptLibraryFixtureSeed{
		{name: "Second repository prompt", text: "second body", usage: 1},
	})
	desktop, dispatcher, tester := newPromptLibraryDesktop(t)
	gate := newPromptListGate()
	t.Cleanup(gate.unblockAll)
	realList := (&service.PromptService{}).ListPrompts
	desktop.promptLibraryList = func(path string) ([]service.PromptInfo, error) {
		if path == firstPath {
			return gate.call(path, realList)
		}
		return realList(path)
	}
	openPromptLibraryRepositoryFromRecent(t, desktop, dispatcher, tester, firstPath, "Prompt Library First", firstImages)
	openPromptLibraryFromToolbar(t, tester)
	first := awaitPromptLibraryCall(t, gate, desktop, dispatcher, tester, 1)

	desktop.switchRecentRepository(secondPath)
	desktop.stateMu.Lock()
	navigationID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, navigationID)
	pumpPromptLibraryUI(t, desktop, dispatcher, tester, func() bool {
		return !desktop.loading && desktop.workspace != nil && desktop.workspace.Repository.Path == secondPath
	}, "repository switch")
	if desktop.promptLibrary.open || desktop.promptLibrary.loading {
		t.Fatalf("repository switch left the old prompt dialog active: %#v", desktop.promptLibrary)
	}

	first.unblock()
	pumpPromptLibraryUI(t, desktop, dispatcher, tester, func() bool {
		return desktop.promptLibrary.active == nil
	}, "stale first-repository result")
	if len(desktop.promptLibrary.items) != 0 || desktop.promptLibrary.open {
		t.Fatalf("old repository prompt result was published after switch: %#v", desktop.promptLibrary)
	}
	openPromptLibraryFromToolbar(t, tester)
	awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
	if len(desktop.promptLibrary.items) != 1 || desktop.promptLibrary.items[0].Name != "Second repository prompt" || tester.HasText("First repository prompt") {
		t.Fatalf("reopened dialog showed data from the wrong repository: state=%#v texts=%q", desktop.promptLibrary, tester.Texts())
	}
}

func TestDesktopCloseWaitsForPromptListServiceBeforeShutdownCompletes(t *testing.T) {
	isolateConfigDir(t)
	path, images := seedPromptLibraryRepository(t, "Prompt Library Close", []promptLibraryFixtureSeed{
		{name: "Close fixture", text: "gated list", usage: 1},
	})
	desktop, dispatcher, tester := newPromptLibraryDesktop(t)
	gate := newPromptListGate()
	t.Cleanup(gate.unblockAll)
	realList := (&service.PromptService{}).ListPrompts
	desktop.promptLibraryList = func(path string) ([]service.PromptInfo, error) {
		return gate.call(path, realList)
	}
	openPromptLibraryRepositoryFromRecent(t, desktop, dispatcher, tester, path, "Prompt Library Close", images)
	openPromptLibraryFromToolbar(t, tester)
	call := awaitPromptLibraryCall(t, gate, desktop, dispatcher, tester, 1)

	desktop.Close()
	shutdown := make(chan error, 1)
	go func() { shutdown <- desktop.WaitForShutdown(context.Background()) }()
	select {
	case err := <-shutdown:
		t.Fatalf("shutdown returned before admitted ListPrompts work completed: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	call.unblock()
	select {
	case err := <-shutdown:
		if err != nil {
			t.Fatalf("shutdown after prompt list completion: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not finish after the prompt service returned")
	}
	if desktop.promptLibrary.open || desktop.promptLibrary.loading {
		t.Fatalf("closed Desktop retained prompt dialog state: %#v", desktop.promptLibrary)
	}
}
