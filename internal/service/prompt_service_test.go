package service

import (
	"fmt"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestPromptServiceAttachEditUndoAndImageInfo(t *testing.T) {
	repoPath := t.TempDir()
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	imageIDs := make([]int64, 2)
	for i := range imageIDs {
		result, insertErr := repo.DB.Exec(`INSERT INTO images(file_path) VALUES (?)`, filepath.Join(repoPath, fmt.Sprintf("image-%d.png", i)))
		if insertErr != nil {
			t.Fatal(insertErr)
		}
		imageIDs[i], err = result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	prompts := &PromptService{}
	undo := &UndoService{}
	original, err := prompts.CreateAndAttachPrompt(repoPath, imageIDs[0], "Original", "exact text", "negative prompt")
	if err != nil {
		t.Fatal(err)
	}
	if err := prompts.AttachPrompt(repoPath, imageIDs[1], original.ID); err != nil {
		t.Fatal(err)
	}
	duplicate, err := prompts.CreateAndAttachPrompt(repoPath, imageIDs[1], "Renamed", "exact text", "negative prompt")
	if err != nil || duplicate.ID != original.ID || duplicate.Name != "Renamed" {
		t.Fatalf("duplicate result=%+v err=%v", duplicate, err)
	}
	distinct, err := prompts.CreateAndAttachPrompt(repoPath, imageIDs[1], "Other negative", "exact text", "different negative")
	if err != nil || distinct.ID == original.ID {
		t.Fatalf("different negative result=%+v err=%v", distinct, err)
	}
	listed, err := prompts.ListPrompts(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	var retained *PromptInfo
	for i := range listed {
		if listed[i].ID == original.ID {
			retained = &listed[i]
		}
	}
	if retained == nil || retained.Name != "Original" || retained.UsageCount != 1 {
		t.Fatalf("duplicate changed first name or usage: %+v", retained)
	}
	// Restore image B's original record before testing editing image A in isolation.
	if err := prompts.AttachPrompt(repoPath, imageIDs[1], original.ID); err != nil {
		t.Fatal(err)
	}
	edited, err := prompts.CreateAndAttachPrompt(repoPath, imageIDs[0], "", "edited text", "negative prompt")
	if err != nil {
		t.Fatal(err)
	}
	if edited.ID == original.ID {
		t.Fatal("direct edit reused original prompt id")
	}

	image, err := (&ImageService{}).GetImage(repoPath, imageIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if image.PromptID != edited.ID || image.PromptName != "" || image.PromptNegative != "negative prompt" {
		t.Fatalf("edited image prompt metadata: %+v", image)
	}
	other, err := (&ImageService{}).GetImage(repoPath, imageIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	if other.PromptID != original.ID || other.PromptName != "Original" || other.PromptNegative != "negative prompt" {
		t.Fatalf("shared image prompt metadata: %+v", other)
	}
	canvas, err := (&ImageService{}).LoadCanvas(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	var canvasImage *ImageInfo
	for i := range canvas.Images {
		if canvas.Images[i].ID == imageIDs[0] {
			canvasImage = &canvas.Images[i]
		}
	}
	if canvasImage == nil || canvasImage.PromptID != edited.ID || canvasImage.PromptNegative != "negative prompt" {
		t.Fatalf("canvas image prompt metadata: %+v", canvasImage)
	}

	for _, replay := range []struct {
		name   string
		run    func(string) (*UndoResult, error)
		wantID int64
	}{
		{"undo edit", undo.Undo, original.ID},
		{"undo attach", undo.Undo, original.ID},
		{"redo attach", undo.Redo, original.ID},
		{"redo edit", undo.Redo, edited.ID},
	} {
		result, replayErr := replay.run(repoPath)
		if replayErr != nil || result == nil || !result.Applied {
			t.Fatalf("%s: result=%+v err=%v", replay.name, result, replayErr)
		}
		current, getErr := (&ImageService{}).GetImage(repoPath, imageIDs[0])
		if getErr != nil {
			t.Fatal(getErr)
		}
		if current.PromptID != replay.wantID {
			t.Fatalf("%s prompt id=%d, want %d", replay.name, current.PromptID, replay.wantID)
		}
		if replay.name == "undo attach" {
			other, getErr := (&ImageService{}).GetImage(repoPath, imageIDs[1])
			if getErr != nil || other.PromptID != distinct.ID {
				t.Fatalf("undo attach changed other image=%+v err=%v", other, getErr)
			}
		}
	}
	if err := prompts.DetachPrompt(repoPath, imageIDs[0]); err != nil {
		t.Fatal(err)
	}
	result, err := undo.Undo(repoPath)
	if err != nil || result == nil || !result.Applied {
		t.Fatalf("undo detach: %+v %v", result, err)
	}
	current, err := (&ImageService{}).GetImage(repoPath, imageIDs[0])
	if err != nil || current.PromptID != edited.ID {
		t.Fatalf("undo detach image=%+v err=%v", current, err)
	}
	result, err = undo.Redo(repoPath)
	if err != nil || result == nil || !result.Applied {
		t.Fatalf("redo detach: %+v %v", result, err)
	}
	current, err = (&ImageService{}).GetImage(repoPath, imageIDs[0])
	if err != nil || current.PromptID != 0 || current.PromptNegative != "" {
		t.Fatalf("redo detach image=%+v err=%v", current, err)
	}
}
