package service

import (
	"errors"
	"strings"
	"testing"

	"loom/internal/store"
)

func TestAttachPromptIfCurrentRejectsChangedAttachmentAndTrash(t *testing.T) {
	path, _, ids := graphFixture(t)
	api := &PromptService{}
	images := &ImageService{}
	first, err := api.CreateAndAttachPrompt(path, ids[0], "First", "first", "first negative")
	if err != nil {
		t.Fatal(err)
	}
	second, err := api.CreateAndAttachPrompt(path, ids[1], "Second", "second", "second negative")
	if err != nil {
		t.Fatal(err)
	}
	before, err := images.GetImage(path, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	// A second SQLite connection can write without the app's process-local owner.
	other, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.DB.Exec("UPDATE images SET prompt_id = ? WHERE id = ?", second.ID, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := AttachPromptIfCurrent(path, *before, first.ID); !errors.Is(err, ErrPromptAttachScopeChanged) {
		t.Fatalf("stale attachment did not fail closed: %v", err)
	}
	current, err := images.GetImage(path, ids[0])
	if err != nil || current.PromptID != second.ID {
		t.Fatalf("stale attachment mutated the row: %+v, %v", current, err)
	}
	if err := images.TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	trashed, err := images.GetImage(path, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := AttachPromptIfCurrent(path, *trashed, first.ID); !errors.Is(err, ErrPromptAttachScopeChanged) {
		t.Fatalf("trashed asset accepted prompt: %v", err)
	}
}

func TestAttachPromptIfCurrentKeepsAttachmentAndUndoCursorOnLogFailure(t *testing.T) {
	path, repo, ids := graphFixture(t)
	api := &PromptService{}
	first, err := api.CreateAndAttachPrompt(path, ids[0], "First", "first body", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := api.CreateAndAttachPrompt(path, ids[1], "Second", "second body", "")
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
	if _, err := repo.DB.Exec(`CREATE TRIGGER reject_prompt_attach_log BEFORE INSERT ON operation_log
		BEGIN SELECT RAISE(ABORT, 'forced prompt history failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := AttachPromptIfCurrent(path, *before, second.ID); err == nil || !strings.Contains(err.Error(), "forced prompt history failure") {
		t.Fatalf("expected history failure, got %v", err)
	}
	current, err := repo.GetImagePromptID(ids[0])
	if err != nil || current == nil || *current != first.ID {
		t.Fatalf("failed log changed the attachment: %v, %v", current, err)
	}
	if got, err := repo.UndoCursor(); err != nil || got != cursor {
		t.Fatalf("failed log changed the undo cursor: %d, %v; want %d", got, err, cursor)
	}
}
