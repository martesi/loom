package service

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"loom/internal/media"
	"loom/internal/store"
)

type ImageService struct {
	Media          media.Processor
	now            func() time.Time
	dimensionProbe func(context.Context, string) (media.Dimensions, error)
}

func (s *ImageService) mediaProcessor() media.Processor {
	if s.Media != nil {
		return s.Media
	}
	return media.FFmpegProcessor{}
}

// InvalidateRenditions is the manual answer to #4's same-size/same-mtime
// limitation: revisions intentionally avoid hashing file contents on requests.
// It removes generated cache files, clears in-memory rendition metadata, and
// serializes with active encodes so the next request regenerates every tier.
func (s *ImageService) InvalidateRenditions(repoPath string) (int, error) {
	return s.invalidateRenditions(context.Background(), repoPath, (*store.Repo).RefreshFingerprints)
}

// InvalidateRegisteredRenditionsContext removes generated previews without registering new sources.
func (s *ImageService) InvalidateRegisteredRenditionsContext(ctx context.Context, repoPath string) (int, error) {
	// Validate cache paths before opening metadata for writes. Deletion checks
	// the paths again and operates on a pinned directory handle.
	for _, rel := range []string{".loom", filepath.Join(".loom", "thumbs"), filepath.Join(".loom", "previews")} {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		dir, err := openPurgePathDir(repoPath, filepath.Join(repoPath, rel))
		if rel != ".loom" && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if err := dir.Close(); err != nil {
			return 0, err
		}
	}
	return s.invalidateRenditions(ctx, repoPath, refreshNativeRenditionSources)
}

func refreshNativeRenditionSources(repo *store.Repo, ctx context.Context) (int, error) {
	p, err := openConfinedPreview(repo.Path)
	if err != nil {
		return 0, err
	}
	defer p.Close()
	return repo.RefreshRegisteredFingerprints(ctx, func(path string) (*os.File, error) {
		rel, err := filepath.Rel(repo.Path, path)
		if err != nil || !filepath.IsLocal(rel) || rel == "." ||
			strings.EqualFold(strings.SplitN(rel, string(filepath.Separator), 2)[0], ".loom") {
			return nil, os.ErrNotExist
		}
		file, err := openRenditionSource(p, rel)
		if err != nil {
			// Unavailable or inadmissible sources cannot produce native
			// renditions. They do not prevent other cache entries being removed.
			return nil, os.ErrNotExist
		}
		return file, nil
	})
}

func (s *ImageService) invalidateRenditions(ctx context.Context, repoPath string, refresh func(*store.Repo, context.Context) (int, error)) (int, error) {
	repo, unlock, err := openOperationRepoContext(ctx, repoPath)
	if err != nil {
		return 0, err
	}
	defer unlock()
	defer repo.Close()
	count := 0
	var releases []func()
	defer func() {
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
	}()
	rows, err := repo.DB.QueryContext(ctx, `SELECT id FROM images`)
	if err != nil {
		return 0, err
	}
	var imageIDs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, err
		}
		imageIDs = append(imageIDs, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	_ = rows.Close()
	for _, id := range imageIDs {
		release, ok := acquirePreviewLock(ctx, fmt.Sprintf("%s\x00%d", repo.Path, id))
		if !ok {
			return count, ctx.Err()
		}
		releases = append(releases, release)
	}
	unlockRenditionRepository := lockRenditionRepository(repo.Path)
	defer unlockRenditionRepository()
	if _, err := refresh(repo, ctx); err != nil {
		return count, err
	}
	clearRenditionMetadataLocked(repo.Path)
	advanceNativePreviewCacheEpoch(repo.Path)
	root, err := openPurgePathDir(repo.Path, repo.Path)
	if err != nil {
		return count, err
	}
	identity, err := purgeDirectoryIdentity(root)
	root.Close()
	if err != nil {
		return count, err
	}
	previewCacheFiles.Lock()
	removed, err := removeSystemPreviewCache(ctx, repo.Path, identity, 0)
	previewCacheFiles.Unlock()
	count += removed
	if err != nil {
		return count, err
	}
	for _, name := range []string{"thumbs", "previews"} {
		dir := filepath.Join(repo.Path, ".loom", name)
		removed, err := removeGeneratedPreviews(ctx, repo.Path, dir)
		count += removed
		if err != nil && !os.IsNotExist(err) {
			return count, err
		}
	}
	return count, nil
}

// Pin the generated directory without following redirects into source folders.
func removeGeneratedPreviews(ctx context.Context, repoPath, dirPath string) (int, error) {
	dir, err := openPurgePathDir(repoPath, dirPath)
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return 0, err
	}
	count := 0
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return count, err
		}
		name := entry.Name()
		if entry.IsDir() || !(strings.HasSuffix(name, ".webp") || strings.HasSuffix(name, ".avif")) {
			continue
		}
		if err := dir.Remove(name); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return count, err
		}
		count++
	}
	return count, nil
}

// RescanRepository discovers sources without generating renditions.
func (s *ImageService) RescanRepository(repoPath string) (int, error) {
	return s.RescanRepositoryContext(context.Background(), repoPath)
}

// RescanRepositoryContext permits callers that own a cancellation context to
// stop source fingerprinting and dimension probing. Completed registrations
// remain committed and count toward the result even if a later probe is canceled.
func (s *ImageService) RescanRepositoryContext(ctx context.Context, repoPath string) (int, error) {
	return s.rescanRepository(ctx, repoPath, false)
}

// RescanNativeRepositoryContext also reclaims obsolete native preview revisions.
func (s *ImageService) RescanNativeRepositoryContext(ctx context.Context, repoPath string) (int, error) {
	return s.rescanRepository(ctx, repoPath, true)
}

func (s *ImageService) rescanRepository(ctx context.Context, repoPath string, prune bool) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return 0, err
	}
	defer unlock()
	defer repo.Close()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	unlockRenditionRepository := lockRenditionRepository(repo.Path)
	var caches [2]*os.Root
	var previous map[int64]string
	if prune {
		caches[0], _ = openPurgePathDir(repo.Path, filepath.Join(repo.Path, ".loom", "thumbs"))
		if root, err := openPurgePathDir(repo.Path, repo.Path); err == nil {
			if identity, err := purgeDirectoryIdentity(root); err == nil {
				caches[1], _ = openSystemPreviewCache(repo.Path, identity, "thumbs", false)
			}
			root.Close()
		}
		for _, cache := range caches {
			if cache != nil {
				defer cache.Close()
			}
		}
		if caches[0] != nil || caches[1] != nil {
			previous = registeredPreviewTokens(ctx, repo)
		}
	}
	changed, err := repo.ScanAndRegisterImages(ctx)
	clearRenditionMetadataLocked(repo.Path)
	if err == nil && changed > 0 && len(previous) > 0 {
		current := registeredPreviewTokens(ctx, repo)
		for _, cache := range caches {
			if cache != nil {
				pruneNativePreviewRevisions(ctx, cache, previous, current)
			}
		}
	}
	unlockRenditionRepository()
	if err != nil {
		return changed, err
	}
	images, err := repo.ListImages()
	if err != nil {
		return changed, err
	}
	for _, image := range images {
		if err := ctx.Err(); err != nil {
			return changed, err
		}
		if image.Width > 0 && image.Height > 0 {
			continue
		}
		before, statErr := os.Stat(image.FilePath)
		if statErr != nil {
			continue
		}
		dimensions, probeErr := s.probeSourceDimensions(ctx, image.FilePath)
		if err := ctx.Err(); err != nil {
			return changed, err
		}
		if probeErr != nil {
			continue
		}
		after, statErr := os.Stat(image.FilePath)
		if statErr != nil || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
			continue
		}
		marker := fmt.Sprintf("stat:%d:%d", after.Size(), after.ModTime().UnixNano())
		if _, err := repo.DB.ExecContext(ctx, `UPDATE images SET width = ?, height = ? WHERE id = ? AND file_path = ? AND file_size = ? AND content_hash = ? AND source_revision = ?`, dimensions.Width, dimensions.Height, image.ID, image.FilePath, after.Size(), marker, image.SourceRevision); err != nil {
			return changed, err
		}
	}
	return changed, ctx.Err()
}

type ImageInfo struct {
	ID             int64   `json:"id"`
	FileName       string  `json:"fileName"`
	FilePath       string  `json:"filePath"`
	ThumbURL       string  `json:"thumbUrl"`
	PreviewURL     string  `json:"previewUrl"`
	FullURL        string  `json:"fullUrl"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	Archived       bool    `json:"archived"`
	Trashed        bool    `json:"trashed"`
	Missing        bool    `json:"missing"`
	Placed         bool    `json:"placed"`
	CanvasX        float64 `json:"canvasX"`
	CanvasY        float64 `json:"canvasY"`
	CanvasW        float64 `json:"canvasW"`
	CanvasH        float64 `json:"canvasH"`
	PromptText     string  `json:"promptText"`
	PromptID       int64   `json:"promptId"`
	PromptName     string  `json:"promptName"`
	PromptNegative string  `json:"promptNegative"`
	GroupID        int64   `json:"groupId"`
	CreatedAt      string  `json:"createdAt"`
}

type RelationshipInfo struct {
	ID             int64   `json:"id"`
	SourceImageID  int64   `json:"sourceImageId"`
	DerivedImageID int64   `json:"derivedImageId"`
	PairingOrder   int64   `json:"pairingOrder"`
	CreatedAt      *string `json:"createdAt"`
}

type GroupInfo struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	CoverImageID int64   `json:"coverImageId"`
	MemberIDs    []int64 `json:"memberIds"`
}

type CanvasData struct {
	Layout        *LayoutSnapshot    `json:"-"` // Native display baseline, when paired with metadata.
	Images        []ImageInfo        `json:"images"`
	Relationships []RelationshipInfo `json:"relationships"`
	Groups        []GroupInfo        `json:"groups"`
}

// SetPosition persists one node's dragged position (manual-layout mode) and
// logs it as a single-entry undo step, capturing the prior position as the
// inverse.
func (s *ImageService) SetPosition(repoPath string, imageID int64, x, y float64) error {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()

	prevX, prevY, hadPos, err := repo.GetCanvasPosition(imageID)
	if err != nil {
		return err
	}
	if !hadPos {
		prevX, prevY = x, y
	}

	if err := repo.SetCanvasPosition(imageID, x, y); err != nil {
		return err
	}

	fwd := step(stepPositions, positionsStepPayload{Entries: []positionEntry{{ImageID: imageID, X: x, Y: y}}})
	inv := step(stepPositions, positionsStepPayload{Entries: []positionEntry{{ImageID: imageID, X: prevX, Y: prevY}}})
	return recordOp(repo, stepPositions, fwd, inv)
}

type PositionUpdate struct {
	ImageID int64   `json:"imageId"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
}

// SetPositions applies a batch of position updates as a single undo step —
// used by "auto-arrange selection" and by applying a computed auto-layout,
// so undoing a one-shot arrange action reverts the whole cluster in one
// step rather than one step per node.
func (s *ImageService) SetPositions(repoPath string, updates []PositionUpdate) error {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()

	before := make([]positionEntry, 0, len(updates))
	after := make([]positionEntry, 0, len(updates))
	for _, u := range updates {
		prevX, prevY, hadPos, err := repo.GetCanvasPosition(u.ImageID)
		if err != nil {
			return err
		}
		if !hadPos {
			prevX, prevY = u.X, u.Y
		}
		before = append(before, positionEntry{ImageID: u.ImageID, X: prevX, Y: prevY})
		after = append(after, positionEntry{ImageID: u.ImageID, X: u.X, Y: u.Y})
		if err := repo.SetCanvasPosition(u.ImageID, u.X, u.Y); err != nil {
			return err
		}
	}

	fwd := step(stepPositions, positionsStepPayload{Entries: after})
	inv := step(stepPositions, positionsStepPayload{Entries: before})
	return recordOp(repo, stepPositions, fwd, inv)
}

// SetSize persists one node's resized width/height (manual-layout mode) and
// logs it as a single-entry undo step, capturing the prior size as the
// inverse. Mirrors SetPosition.
func (s *ImageService) SetSize(repoPath string, imageID int64, w, h float64) error {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()

	prevW, prevH, hadSize, err := repo.GetCanvasSize(imageID)
	if err != nil {
		return err
	}
	if !hadSize {
		prevW, prevH = w, h
	}

	if err := repo.SetCanvasSize(imageID, w, h); err != nil {
		return err
	}

	fwd := step(stepSizes, sizesStepPayload{Entries: []sizeEntry{{ImageID: imageID, W: w, H: h}}})
	inv := step(stepSizes, sizesStepPayload{Entries: []sizeEntry{{ImageID: imageID, W: prevW, H: prevH}}})
	return recordOp(repo, stepSizes, fwd, inv)
}

func (s *ImageService) SetArchived(repoPath string, imageID int64, archived bool) error {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()

	image, err := repo.GetImageByID(imageID)
	if err != nil {
		return err
	}
	if image.Trashed || image.ImportUndone {
		return fmt.Errorf("asset %d cannot change archive state: trashed=%t import undone=%t", imageID, image.Trashed, image.ImportUndone)
	}
	if image.Archived == archived {
		return nil
	}
	if err := repo.SetArchived(imageID, archived); err != nil {
		return err
	}
	fwd := archivedStepPayload{ImageID: imageID, Archived: archived}
	inv := archivedStepPayload{ImageID: imageID, Archived: image.Archived}
	return recordOp(repo, stepSetArchived, step(stepSetArchived, fwd), step(stepSetArchived, inv))
}

// TrashImage flags an image as trashed, hiding it from the board, and
// physically moves the file into .loom/trash/ (see store.SetTrashed).
func (s *ImageService) TrashImage(repoPath string, imageID int64) error {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()

	if err := repo.SetTrashed(imageID, true); err != nil {
		return err
	}
	fwd := trashedStepPayload{ImageID: imageID, Trashed: true}
	inv := trashedStepPayload{ImageID: imageID, Trashed: false}
	return recordOp(repo, stepSetTrashed, step(stepSetTrashed, fwd), step(stepSetTrashed, inv))
}

// RestoreImage un-flags a previously trashed image.
func (s *ImageService) RestoreImage(repoPath string, imageID int64) error {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()

	if err := repo.SetTrashed(imageID, false); err != nil {
		return err
	}
	fwd := trashedStepPayload{ImageID: imageID, Trashed: false}
	inv := trashedStepPayload{ImageID: imageID, Trashed: true}
	return recordOp(repo, stepSetTrashed, step(stepSetTrashed, fwd), step(stepSetTrashed, inv))
}

// DirListing is Explorer's non-recursive view of one directory under the
// repo root: subdirectory names plus every media file in it, reusing
// ImageInfo's shape (same fields LoadCanvas and Assets return) so Explorer
// can share their row rendering rather than needing its own shape.
type DirListing struct {
	RelPath string      `json:"relPath"`
	Dirs    []string    `json:"dirs"`
	Files   []ImageInfo `json:"files"`
}

// ListDirectory lists relPath (relative to repoPath), non-recursively.
// Every media file it finds is registered in the images table first (the
// same INSERT OR IGNORE idiom ScanAndRegisterImages uses for repo-wide
// discovery), so every returned file always has a real row — drag-and-drop
// from Explorer never needs to special-case "not yet imported".
func (s *ImageService) ListDirectory(repoPath, relPath string) (*DirListing, error) {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return nil, err
	}
	defer unlock()
	defer repo.Close()

	listing, err := repo.ListDirectory(relPath)
	if err != nil {
		return nil, err
	}

	out := &DirListing{
		RelPath: listing.RelPath,
		Dirs:    listing.Dirs,
		Files:   make([]ImageInfo, len(listing.Files)),
	}
	for i, img := range listing.Files {
		_, statErr := os.Stat(img.FilePath)
		out.Files[i] = ImageInfo{
			ID:             img.ID,
			FileName:       filepath.Base(img.FilePath),
			FilePath:       img.FilePath,
			ThumbURL:       thumbURL(repoPath, img.ID, img.FilePath),
			PreviewURL:     previewURLForImage(repoPath, img),
			FullURL:        fullURL(repoPath, img.ID),
			Width:          img.Width,
			Height:         img.Height,
			Archived:       img.Archived,
			Trashed:        img.Trashed,
			Missing:        statErr != nil,
			Placed:         img.HasCanvasPos,
			CanvasX:        img.CanvasX,
			CanvasY:        img.CanvasY,
			CanvasW:        img.CanvasW,
			CanvasH:        img.CanvasH,
			PromptText:     img.PromptText,
			PromptID:       img.PromptID,
			PromptName:     img.PromptName,
			PromptNegative: img.PromptNegative,
			GroupID:        img.GroupID,
			CreatedAt:      img.CreatedAt,
		}
	}
	return out, nil
}

// CreateDirectory creates a new folder named name inside parentRelPath
// (relative to repoPath; "" for the repo root) — Explorer's "New folder"
// action, reached from its empty-space context menu. Not undo-logged: a
// fresh empty folder has no corresponding database row (see
// store.CreateDirectory), unlike every other Explorer mutation here.
func (s *ImageService) CreateDirectory(repoPath, parentRelPath, name string) error {
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		return err
	}
	defer repo.Close()

	return repo.CreateDirectory(parentRelPath, name)
}

// MoveFile renames/moves an image's file to newRelPath (relative to
// repoPath) and logs the move as an undoable step. Both undo and redo of
// this step reuse store.MoveFile — see moveFileStepPayload in
// undo_service.go for how the forward/inverse pair is built by swapping
// which relative path is the target.
func (s *ImageService) MoveFile(repoPath string, imageID int64, newRelPath string) (oldPath, newPath string, err error) {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return "", "", err
	}
	defer unlock()
	defer repo.Close()

	return moveFileAndRecord(repoPath, repo, imageID, newRelPath)
}

func moveFileAndRecord(repoPath string, repo *store.Repo, imageID int64, newRelPath string) (oldPath, newPath string, err error) {
	oldPath, newPath, err = repo.MoveFile(imageID, newRelPath)
	if err != nil {
		return "", "", err
	}

	oldRel, relErr := filepath.Rel(repoPath, oldPath)
	if relErr != nil {
		oldRel = oldPath
	}
	newRel, relErr := filepath.Rel(repoPath, newPath)
	if relErr != nil {
		newRel = newPath
	}

	fwd := moveFileStepPayload{ImageID: imageID, OldPath: oldRel, NewPath: newRel}
	inv := moveFileStepPayload{ImageID: imageID, OldPath: newRel, NewPath: oldRel}
	if err := recordOp(repo, stepMoveFile, step(stepMoveFile, fwd), step(stepMoveFile, inv)); err != nil {
		return "", "", err
	}
	return oldPath, newPath, nil
}
