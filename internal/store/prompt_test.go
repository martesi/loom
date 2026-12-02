package store

import "testing"

func TestPromptDeduplicationAndUsage(t *testing.T) {
	repo, err := Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	first, err := repo.FindOrCreatePrompt("first", "  exact prompt  ", "negative")
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := repo.FindOrCreatePrompt("second", "  exact prompt  ", "negative")
	if err != nil {
		t.Fatal(err)
	}
	differentNegative, err := repo.FindOrCreatePrompt("other", "  exact prompt  ", "negative ")
	if err != nil {
		t.Fatal(err)
	}
	differentWhitespace, err := repo.FindOrCreatePrompt("other", "exact prompt", "negative")
	if err != nil {
		t.Fatal(err)
	}
	if first != duplicate || first == differentNegative || first == differentWhitespace {
		t.Fatalf("dedup ids: first=%d duplicate=%d negative=%d whitespace=%d", first, duplicate, differentNegative, differentWhitespace)
	}
	var retainedName string
	if err := repo.DB.QueryRow(`SELECT COALESCE(name, '') FROM prompts WHERE id = ?`, first).Scan(&retainedName); err != nil {
		t.Fatal(err)
	}
	if retainedName != "first" {
		t.Fatalf("duplicate changed first-created name: %q", retainedName)
	}

	imageIDs := make([]int64, 2)
	for i := range imageIDs {
		result, err := repo.DB.Exec(`INSERT INTO images(file_path) VALUES (?)`, t.TempDir()+"/image")
		if err != nil {
			t.Fatal(err)
		}
		imageIDs[i], err = result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.SetImagePrompt(imageIDs[0], &first); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetImagePrompt(imageIDs[1], &first); err != nil {
		t.Fatal(err)
	}
	prompts, err := repo.ListPrompts()
	if err != nil {
		t.Fatal(err)
	}
	var usage int
	if err := repo.DB.QueryRow(`SELECT COUNT(*) FROM images WHERE prompt_id = ?`, first).Scan(&usage); err != nil {
		t.Fatal(err)
	}
	if usage != 2 {
		t.Fatalf("usage after attach=%d, want 2", usage)
	}
	found := false
	for _, prompt := range prompts {
		if prompt.ID == first {
			found = true
			if prompt.UsageCount != 2 {
				t.Fatalf("listed usage after attach=%d, want 2", prompt.UsageCount)
			}
			break
		}
	}
	if !found {
		t.Fatal("attached prompt missing from ListPrompts")
	}
	if err := repo.SetImagePrompt(imageIDs[0], nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.DB.QueryRow(`SELECT COUNT(*) FROM images WHERE prompt_id = ?`, first).Scan(&usage); err != nil {
		t.Fatal(err)
	}
	if usage != 1 {
		t.Fatalf("usage after detach=%d, want 1", usage)
	}
	if err := repo.SetImagePrompt(imageIDs[1], nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.DB.QueryRow(`SELECT COUNT(*) FROM images WHERE prompt_id = ?`, first).Scan(&usage); err != nil {
		t.Fatal(err)
	}
	if usage != 0 {
		t.Fatalf("usage after all detach=%d, want 0", usage)
	}
	prompts, err = repo.ListPrompts()
	if err != nil {
		t.Fatal(err)
	}
	found = false
	for _, prompt := range prompts {
		if prompt.ID == first {
			found = true
			if prompt.UsageCount != 0 {
				t.Fatalf("listed usage after detach=%d, want 0", prompt.UsageCount)
			}
			break
		}
	}
	if !found {
		t.Fatal("detached prompt missing from ListPrompts")
	}
}
