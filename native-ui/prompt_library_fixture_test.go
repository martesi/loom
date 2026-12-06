package nativeui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/store"
)

type promptLibraryFixtureSeed struct {
	name     string
	text     string
	negative string
	usage    int
}

func seedPromptLibraryRepository(t *testing.T, name string, seeds []promptLibraryFixtureSeed) (string, int) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	imageIndex := 0
	for index, seed := range seeds {
		promptID, err := repository.FindOrCreatePrompt(seed.name, seed.text, seed.negative)
		if err != nil {
			_ = repository.Close()
			t.Fatal(err)
		}
		createdAt := time.Date(2020, time.January, index+1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
		if _, err := repository.DB.Exec(`UPDATE prompts SET created_at = ? WHERE id = ?`, createdAt, promptID); err != nil {
			_ = repository.Close()
			t.Fatal(err)
		}
		for range seed.usage {
			imageIndex++
			result, err := repository.DB.Exec(`INSERT INTO images(file_path) VALUES (?)`, filepath.Join(path, fmt.Sprintf("disposable-%d.png", imageIndex)))
			if err != nil {
				_ = repository.Close()
				t.Fatal(err)
			}
			imageID, err := result.LastInsertId()
			if err != nil {
				_ = repository.Close()
				t.Fatal(err)
			}
			if err := repository.SetImagePrompt(imageID, &promptID); err != nil {
				_ = repository.Close()
				t.Fatal(err)
			}
		}
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := repoapp.New(nil).Open(path); err != nil {
		t.Fatal(err)
	}
	return path, imageIndex
}

func snapshotPromptLibraryMutationRows(t *testing.T, path string) map[string][]string {
	t.Helper()
	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repository.Close()

	snapshots := make(map[string][]string)
	for _, table := range []string{
		"images", "relationships", "image_tags", "groups", "tags", "boards", "board_images", "layout_revision", "schema_migrations",
	} {
		var exists bool
		if err := repository.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)`, table).Scan(&exists); err != nil {
			t.Fatalf("check snapshot table %s: %v", table, err)
		}
		if !exists {
			snapshots[table] = []string{"<absent>"}
			continue
		}
		rows, err := repository.DB.Query(`SELECT * FROM ` + table + ` ORDER BY rowid`)
		if err != nil {
			t.Fatalf("query snapshot table %s: %v", table, err)
		}
		columns, err := rows.Columns()
		if err != nil {
			_ = rows.Close()
			t.Fatalf("read snapshot table %s columns: %v", table, err)
		}
		snapshots[table] = append(snapshots[table], strings.Join(columns, "\x00"))
		for rows.Next() {
			values := make([]any, len(columns))
			scanTargets := make([]any, len(columns))
			for index := range values {
				scanTargets[index] = &values[index]
			}
			if err := rows.Scan(scanTargets...); err != nil {
				_ = rows.Close()
				t.Fatalf("scan snapshot table %s: %v", table, err)
			}
			fields := make([]string, len(values))
			for index, value := range values {
				if bytes, ok := value.([]byte); ok {
					fields[index] = fmt.Sprintf("bytes:%x", bytes)
				} else {
					fields[index] = fmt.Sprintf("%T:%#v", value, value)
				}
			}
			snapshots[table] = append(snapshots[table], strings.Join(fields, "\x00"))
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			t.Fatalf("read snapshot table %s: %v", table, err)
		}
		if err := rows.Close(); err != nil {
			t.Fatalf("close snapshot table %s: %v", table, err)
		}
	}
	return snapshots
}

func newPromptLibraryDesktop(t *testing.T) (*Desktop, *queuedDispatcher, *ui.Tester) {
	t.Helper()
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	tester := ui.NewTester(desktop.View, 1000, 720)
	t.Cleanup(func() { closeNoOwnerDesktopAndWait(t, desktop) })
	return desktop, dispatcher, tester
}

func openPromptLibraryRepositoryFromRecent(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, path, name string, imageCount int) {
	t.Helper()
	row := fmt.Sprintf("%s, %s, %d images, Opened just now", name, path, imageCount)
	if imageCount == 1 {
		row = fmt.Sprintf("%s, %s, 1 image, Opened just now", name, path)
	}
	if err := tester.Click(row); err != nil {
		t.Fatalf("open repository from Recent: %v; rows=%q", err, tester.Texts())
	}
	desktop.stateMu.Lock()
	commandID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, commandID)
	pumpPromptLibraryUI(t, desktop, dispatcher, tester, func() bool {
		return !desktop.loading && desktop.workspace != nil && desktop.workspace.Repository.Path == path
	}, "Recent repository open")
}

func openPromptLibraryFromToolbar(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if err := tester.Click("Repository actions"); err != nil {
		t.Fatalf("open repository actions: %v; texts=%q", err, tester.Texts())
	}
	if err := tester.Click("Prompt library…"); err != nil {
		t.Fatalf("open Prompt library: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
}

func pumpPromptLibraryUI(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, done func() bool, description string) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for !done() {
		select {
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s: loading=%v error=%q texts=%q", description,
				desktop.promptLibrary.loading, desktop.promptLibrary.errorText, tester.Texts())
		}
	}
	tester.Frame()
}

func awaitPromptLibraryCall(t *testing.T, gate *promptListGate, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, callNumber int) *promptListInvocation {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case call := <-gate.started:
			if call.number != callNumber {
				t.Fatalf("prompt service call number = %d, want %d", call.number, callNumber)
			}
			return call
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case <-deadline.C:
			t.Fatalf("timed out waiting for prompt service call %d", callNumber)
			return nil
		}
	}
}

func awaitPromptLibraryLoaded(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	pumpPromptLibraryUI(t, desktop, dispatcher, tester, func() bool {
		return !desktop.promptLibrary.loading && desktop.promptLibrary.active == nil
	}, "prompt library result")
}

func replacePromptLibrarySearch(t *testing.T, tester *ui.Tester, query string) {
	t.Helper()
	if err := tester.Click("Search prompts"); err != nil {
		t.Fatalf("focus prompt search: %v", err)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type(query)
	tester.Frame()
}
