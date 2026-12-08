package service

import (
	"errors"
	"testing"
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
	if err := api.AttachPrompt(path, ids[0], second.ID); err != nil {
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
