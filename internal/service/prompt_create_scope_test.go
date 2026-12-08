package service

import (
	"errors"
	"strings"
	"testing"

	"loom/internal/store"
)

func TestCreateAndAttachPromptIfCurrentLeavesNoPromptOnStaleTargets(t *testing.T) {
	path, repo, ids := graphFixture(t)
	api := &PromptService{}
	before, err := (&ImageService{}).GetImage(path, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	otherPrompt, err := api.CreateAndAttachPrompt(path, ids[1], "Other", "other body", "other negative")
	if err != nil {
		t.Fatal(err)
	}
	writer, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err := writer.DB.Exec("UPDATE images SET prompt_id = ? WHERE id = ?", otherPrompt.ID, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := CreateAndAttachPromptIfCurrent(path, *before, "Stale", "stale body", "negative"); !errors.Is(err, ErrPromptAttachScopeChanged) {
		t.Fatalf("changed attachment accepted new prompt: %v", err)
	}
	before, err = (&ImageService{}).GetImage(path, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	if err := CreateAndAttachPromptIfCurrent(path, *before, "Trash", "trash body", "negative"); !errors.Is(err, ErrPromptAttachScopeChanged) {
		t.Fatalf("trashed asset accepted new prompt: %v", err)
	}
	rows, err := repo.ListPrompts()
	if err != nil || len(rows) != 1 || rows[0].ID != otherPrompt.ID || rows[0].UsageCount != 2 {
		t.Fatalf("stale submission changed records or assignments: %+v, %v", rows, err)
	}
}

func TestCreateAndAttachPromptIfCurrentRollsBackNewRowWhenHistoryFails(t *testing.T) {
	path, repo, ids := graphFixture(t)
	api := &PromptService{}
	old, err := api.CreateAndAttachPrompt(path, ids[0], "Original", "original body", "negative")
	if err != nil {
		t.Fatal(err)
	}
	before, err := (&ImageService{}).GetImage(path, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := repo.UndoCursor()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`CREATE TRIGGER reject_prompt_create_log BEFORE INSERT ON operation_log
		BEGIN SELECT RAISE(ABORT, 'forced prompt create history failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := CreateAndAttachPromptIfCurrent(path, *before, "New", "new body", "negative"); err == nil ||
		!strings.Contains(err.Error(), "forced prompt create history failure") {
		t.Fatalf("expected history failure, got %v", err)
	}
	rows, err := repo.ListPrompts()
	if err != nil || len(rows) != 1 || rows[0].ID != old.ID || rows[0].UsageCount != 1 {
		t.Fatalf("history failure left new record or changed assignment: %+v, %v", rows, err)
	}
	if got, err := repo.UndoCursor(); err != nil || got != cursor {
		t.Fatalf("history failure changed undo cursor: %d, %v; want %d", got, err, cursor)
	}
	if _, err := repo.DB.Exec("DROP TRIGGER reject_prompt_create_log"); err != nil {
		t.Fatal(err)
	}
	if err := CreateAndAttachPromptIfCurrent(path, *before, "New", "new body", "negative"); err != nil {
		t.Fatal(err)
	}
	mustUndo(t, &UndoService{}, path, false)
	id, err := repo.GetImagePromptID(ids[0])
	if err != nil || id == nil || *id != old.ID {
		t.Fatalf("undo did not restore original prompt: %v, %v", id, err)
	}
	mustUndo(t, &UndoService{}, path, true)
	rows, err = repo.ListPrompts()
	if err != nil || len(rows) != 2 || rows[0].Name != "New" || rows[0].UsageCount != 1 ||
		rows[1].ID != old.ID || rows[1].UsageCount != 0 {
		t.Fatalf("redo did not restore same prompt assignment: %+v, %v", rows, err)
	}
}
