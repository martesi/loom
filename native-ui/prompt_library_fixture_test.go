package nativeui

import (
	"fmt"
	"os"
	"path/filepath"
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
	opened, err := repoapp.New(nil).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return opened.Path, imageIndex
}

func seedPromptLibraryBrowseAssociations(t *testing.T, path string) {
	t.Helper()
	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := repository.Close(); err != nil {
			t.Errorf("close prompt-library fixture repository: %v", err)
		}
	}()

	images := []struct {
		id       int64
		promptID int64
		width    int
		height   int
		fileSize int64
		content  string
		canvasX  float64
		canvasY  float64
		canvasW  float64
		canvasH  float64
	}{
		{id: 1, promptID: 1, width: 512, height: 384, fileSize: 101, content: "fixture-image-hash-1", canvasX: 12.5, canvasY: -34.25, canvasW: 256, canvasH: 192},
		{id: 2, promptID: 1, width: 640, height: 480, fileSize: 202, content: "fixture-image-hash-2", canvasX: 410, canvasY: 220, canvasW: 144, canvasH: 192},
		{id: 3, promptID: 2, width: 300, height: 400, fileSize: 303, content: "fixture-image-hash-3", canvasX: -80, canvasY: 55.5, canvasW: 300, canvasH: 210},
	}
	tx, err := repository.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for _, image := range images {
		if _, err := tx.Exec(`UPDATE images SET width = ?, height = ?, file_size = ?, content_hash = ?, canvas_x = ?, canvas_y = ?, canvas_w = ?, canvas_h = ? WHERE id = ? AND prompt_id = ?`,
			image.width, image.height, image.fileSize, image.content, image.canvasX, image.canvasY, image.canvasW, image.canvasH, image.id, image.promptID); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed image metadata and geometry for image %d: %v", image.id, err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (1, 3)`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("seed prompt-library relationship: %v", err)
	}
	tagResult, err := tx.Exec(`INSERT INTO tags(name) VALUES ('prompt-library-fixture-tag')`)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("seed prompt-library tag: %v", err)
	}
	tagID, err := tagResult.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("read prompt-library tag id: %v", err)
	}
	if _, err := tx.Exec(`INSERT INTO image_tags(image_id, tag_id) VALUES (1, ?)`, tagID); err != nil {
		_ = tx.Rollback()
		t.Fatalf("seed prompt-library image-tag association: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var promptCount, distinctTimestamps, unnamedPrompts int
	if err := repository.DB.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT created_at), SUM(name IS NULL) FROM prompts`).Scan(&promptCount, &distinctTimestamps, &unnamedPrompts); err != nil {
		t.Fatalf("assert prompt-library prompt seed: %v", err)
	}
	if promptCount != 3 || distinctTimestamps != 3 || unnamedPrompts != 1 {
		t.Fatalf("seeded prompts = (%d total, %d timestamps, %d unnamed), want (3, 3, 1)", promptCount, distinctTimestamps, unnamedPrompts)
	}
	rows, err := repository.DB.Query(`SELECT id, prompt_id, width, height, file_size, content_hash, canvas_x, canvas_y, canvas_w, canvas_h FROM images ORDER BY id`)
	if err != nil {
		t.Fatalf("query prompt-library image seed: %v", err)
	}
	for _, want := range images {
		var got struct {
			id       int64
			promptID int64
			width    int
			height   int
			fileSize int64
			content  string
			x, y, w  float64
			h        float64
		}
		if !rows.Next() {
			_ = rows.Close()
			t.Fatalf("image seed ended before image %d: %v", want.id, rows.Err())
		}
		if err := rows.Scan(&got.id, &got.promptID, &got.width, &got.height, &got.fileSize, &got.content, &got.x, &got.y, &got.w, &got.h); err != nil {
			_ = rows.Close()
			t.Fatalf("scan prompt-library image seed: %v", err)
		}
		if got.id != want.id || got.promptID != want.promptID || got.width != want.width || got.height != want.height || got.fileSize != want.fileSize || got.content != want.content || got.x != want.canvasX || got.y != want.canvasY || got.w != want.canvasW || got.h != want.canvasH {
			_ = rows.Close()
			t.Fatalf("seeded image = %#v, want fixture row %#v", got, want)
		}
	}
	if rows.Next() {
		_ = rows.Close()
		t.Fatal("prompt-library fixture contains more than three image rows")
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		t.Fatalf("read prompt-library image seed: %v", err)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close prompt-library image seed: %v", err)
	}
	var relationships, associations, boardTables int
	if err := repository.DB.QueryRow(`SELECT COUNT(*) FROM relationships WHERE source_image_id = 1 AND derived_image_id = 3`).Scan(&relationships); err != nil {
		t.Fatalf("assert prompt-library relationship seed: %v", err)
	}
	if err := repository.DB.QueryRow(`SELECT COUNT(*) FROM image_tags it JOIN tags t ON t.id = it.tag_id WHERE it.image_id = 1 AND t.name = 'prompt-library-fixture-tag'`).Scan(&associations); err != nil {
		t.Fatalf("assert prompt-library image-tag seed: %v", err)
	}
	if err := repository.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name IN ('boards', 'board_images')`).Scan(&boardTables); err != nil {
		t.Fatalf("assert retired board tables are absent: %v", err)
	}
	if relationships != 1 || associations != 1 || boardTables != 0 {
		t.Fatalf("seeded associations = (relationship %d, image-tag %d, retired board tables %d), want (1, 1, 0)", relationships, associations, boardTables)
	}
}

func newPromptLibraryDesktop(t *testing.T) (*Desktop, *queuedDispatcher, *ui.Tester) {
	t.Helper()
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	tester := ui.NewTester(desktop.View, float32(1000), float32(720))
	t.Cleanup(func() { closeNoOwnerDesktopAndWait(t, desktop) })
	return desktop, dispatcher, tester
}

func openPromptLibraryRepositoryFromRecent(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, path, name string, imageCount int) {
	t.Helper()
	var recent *repoapp.Repository
	for index := range desktop.recent {
		if desktop.recent[index].ID == path {
			recent = &desktop.recent[index]
			break
		}
	}
	if recent == nil {
		t.Fatalf("canonical repository %q is missing from Recent: %#v", path, desktop.recent)
	}
	if recent.Name != name || recent.Path != path || recent.ImageCount != imageCount {
		t.Fatalf("Recent record for %q = %#v, want name %q, canonical path %q, and %d images", path, *recent, name, path, imageCount)
	}
	row := fmt.Sprintf("%s, %s, %d images, %s", recent.Name, recent.Path, recent.ImageCount, recent.OpenedAt)
	if recent.ImageCount == 1 {
		row = fmt.Sprintf("%s, %s, 1 image, %s", recent.Name, recent.Path, recent.OpenedAt)
	}
	if err := tester.Click(row); err != nil {
		t.Fatalf("open exact Recent row %q: %v; rows=%q", row, err, tester.Texts())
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
