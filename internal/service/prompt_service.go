package service

import (
	"database/sql"
	"encoding/json"
	"errors"

	"loom/internal/store"
)

// PromptService backs the manual prompt attach/reuse picker (docs/init.md
// Stage 1: "browse-and-pick list over the managed prompt library... backed
// by FindOrCreate-by-hash so picking and dedup don't fight"). Prompt
// automation from generation tooling is explicitly out of scope — every
// prompt in the library got there because a user typed or picked one.
type PromptService struct{}

type PromptInfo struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Text       string `json:"text"`
	Negative   string `json:"negative"`
	UsageCount int    `json:"usageCount"`
}

func toPromptInfo(p store.PromptWithUsage) PromptInfo {
	return PromptInfo{
		ID:         p.ID,
		Name:       p.Name,
		Text:       p.Text,
		Negative:   p.Negative,
		UsageCount: p.UsageCount,
	}
}

// ListPrompts returns the whole managed prompt library for the picker's
// browse list.
func (s *PromptService) ListPrompts(repoPath string) ([]PromptInfo, error) {
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		return nil, err
	}
	defer repo.Close()

	prompts, err := repo.ListPrompts()
	if err != nil {
		return nil, err
	}
	out := make([]PromptInfo, len(prompts))
	for i, p := range prompts {
		out[i] = toPromptInfo(p)
	}
	return out, nil
}

// attachPrompt shares the attachment and undo path for the browse picker and
// create flow. The native picker supplies the exact source it confirmed.
func attachPrompt(repo *store.Repo, imageID int64, before *ImageInfo, resolve func(*sql.Tx) (int64, error)) error {
	if err := repo.PrepareOperationLog(); err != nil {
		return err
	}
	tx, err := repo.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Reserve the SQLite writer before reading: the repository operation lock
	// alone does not prevent another process from changing the attachment.
	if _, err := tx.Exec("UPDATE images SET id = id WHERE 0"); err != nil {
		return err
	}
	var prev sql.NullInt64
	var path string
	var trashed, undone bool
	err = tx.QueryRow("SELECT prompt_id, file_path, trashed, import_undone FROM images WHERE id = ?", imageID).
		Scan(&prev, &path, &trashed, &undone)
	if before != nil && (errors.Is(err, sql.ErrNoRows) ||
		err == nil && (trashed || undone || path != before.FilePath || prev.Int64 != before.PromptID)) {
		return ErrPromptAttachScopeChanged
	}
	if err != nil {
		return err
	}
	promptID, err := resolve(tx)
	if err != nil {
		return err
	}
	if prev.Valid && prev.Int64 == promptID {
		return nil // already attached — no-op, nothing to log
	}
	if _, err := tx.Exec("UPDATE images SET prompt_id = ? WHERE id = ?", promptID, imageID); err != nil {
		return err
	}
	forward, err := json.Marshal(step(stepSetPrompt, promptStepPayload{ImageID: imageID, PromptID: promptID, HasPrompt: true}))
	if err != nil {
		return err
	}
	inverse, err := json.Marshal(step(stepSetPrompt, promptStepPayload{ImageID: imageID, PromptID: prev.Int64, HasPrompt: prev.Valid}))
	if err != nil {
		return err
	}
	if err := repo.RecordOperationInTx(tx, stepSetPrompt, string(forward), string(inverse)); err != nil {
		return err
	}
	return repo.CommitOperationLogTx(tx)
}

// AttachPrompt points imageID at an existing prompt from the library
// (the "reuse" half of the picker).
func (s *PromptService) AttachPrompt(repoPath string, imageID, promptID int64) error {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()

	return attachPrompt(repo, imageID, nil, func(*sql.Tx) (int64, error) { return promptID, nil })
}

// ErrPromptAttachScopeChanged means the picker no longer names the current asset.
var ErrPromptAttachScopeChanged = errors.New("prompt attachment target changed")

// AttachPromptIfCurrent uses the same attachment and undo path as AttachPrompt,
// but verifies the native picker's asset and prior attachment under the owner.
func AttachPromptIfCurrent(repoPath string, before ImageInfo, promptID int64) error {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()

	return attachPrompt(repo, before.ID, &before, func(*sql.Tx) (int64, error) { return promptID, nil })
}

// CreateAndAttachPrompt finds-or-creates a prompt by text+negative (dedup
// key) and attaches it to imageID — the "manual attach" half of the
// picker, for a prompt that isn't in the library yet.
func (s *PromptService) CreateAndAttachPrompt(repoPath string, imageID int64, name, text, negative string) (*PromptInfo, error) {
	return createAndAttachPrompt(repoPath, imageID, nil, name, text, negative)
}

// CreateAndAttachPromptIfCurrent verifies the confirmed asset before creating or attaching a prompt.
func CreateAndAttachPromptIfCurrent(repoPath string, before ImageInfo, name, text, negative string) error {
	if text == "" {
		return errors.New("prompt text is required")
	}
	_, err := createAndAttachPrompt(repoPath, before.ID, &before, name, text, negative)
	return err
}

func createAndAttachPrompt(repoPath string, imageID int64, before *ImageInfo, name, text, negative string) (*PromptInfo, error) {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return nil, err
	}
	defer unlock()
	defer repo.Close()

	var promptID int64
	err = attachPrompt(repo, imageID, before, func(tx *sql.Tx) (int64, error) {
		var err error
		promptID, err = store.FindOrCreatePromptInTx(tx, name, text, negative)
		return promptID, err
	})
	if err != nil {
		return nil, err
	}
	return &PromptInfo{ID: promptID, Name: name, Text: text, Negative: negative}, nil
}

// DetachPrompt clears whatever prompt imageID has attached, if any.
func (s *PromptService) DetachPrompt(repoPath string, imageID int64) error {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()

	prev, err := repo.GetImagePromptID(imageID)
	if err != nil {
		return err
	}
	if prev == nil {
		return nil // no-op — nothing attached to detach
	}
	if err := repo.SetImagePrompt(imageID, nil); err != nil {
		return err
	}
	fwd := promptStepPayload{ImageID: imageID, HasPrompt: false}
	inv := promptStepPayload{ImageID: imageID, PromptID: *prev, HasPrompt: true}
	return recordOp(repo, stepSetPrompt, step(stepSetPrompt, fwd), step(stepSetPrompt, inv))
}
