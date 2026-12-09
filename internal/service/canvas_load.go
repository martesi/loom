package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"loom/internal/media"
	"loom/internal/store"
)

// LoadCanvas discovers assets without implicitly placing them.
func (s *ImageService) LoadCanvas(repoPath string) (*CanvasData, error) {
	return s.loadCanvasContext(context.Background(), repoPath)
}

// LoadCanvasContext stops discovery and dimension probing when ctx is canceled.
func LoadCanvasContext(ctx context.Context, repoPath string) (*CanvasData, error) {
	return (&ImageService{}).loadCanvasContext(ctx, repoPath)
}

func (s *ImageService) loadCanvasContext(ctx context.Context, repoPath string) (*CanvasData, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return nil, err
	}
	defer unlock()
	defer repo.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := s.purgeExpiredTrash(repo); err != nil {
		return nil, err
	}

	unlockRenditionRepository := lockRenditionRepository(repo.Path)
	registerErr := func() error {
		defer unlockRenditionRepository()
		_, err := repo.RegisterImages(ctx)
		clearRenditionMetadataLocked(repo.Path)
		return err
	}()
	if registerErr != nil {
		return nil, registerErr
	}

	allImages, err := repo.ListImages()
	if err != nil {
		return nil, err
	}

	missingByID := make(map[int64]bool, len(allImages))
	for i := range allImages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		img := &allImages[i]
		info, statErr := os.Stat(img.FilePath)
		if statErr != nil {
			missingByID[img.ID] = true
			continue
		}
		if img.Width != 0 && img.Height != 0 {
			continue
		}
		dimensions, probeErr := s.probeSourceDimensions(ctx, img.FilePath)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if probeErr != nil {
			continue
		}
		after, statErr := os.Stat(img.FilePath)
		if statErr != nil || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
			continue
		}
		marker := fmt.Sprintf("stat:%d:%d", info.Size(), info.ModTime().UnixNano())
		if _, err := repo.DB.ExecContext(ctx, `UPDATE images SET width = ?, height = ? WHERE id = ? AND file_path = ? AND file_size = ? AND content_hash = ? AND source_revision = ?`, dimensions.Width, dimensions.Height, img.ID, img.FilePath, info.Size(), marker, img.SourceRevision); err != nil {
			continue
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return readCanvasData(repoPath, repo, missingByID)
}

// ReadCanvas reads registered metadata and layout for history reconciliation.
// Unlike LoadCanvas, it does not discover media, recover imports or expire Trash.
func ReadCanvas(ctx context.Context, repoPath string) (*CanvasData, error) {
	repo, err := store.OpenReadOnly(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	canvas, err := readCanvasData(repoPath, repo, nil)
	if err != nil {
		return nil, err
	}
	canvas.Layout, err = readLayoutSnapshot(repo)
	if err != nil {
		return nil, err
	}
	return canvas, ctx.Err()
}

func readCanvasData(repoPath string, repo *store.Repo, missingByID map[int64]bool) (*CanvasData, error) {
	boardImages, err := repo.ListImages()
	if err != nil {
		return nil, err
	}

	boardImageIDs := make([]int64, len(boardImages))
	boardIDSet := make(map[int64]bool, len(boardImages))
	for i, img := range boardImages {
		boardImageIDs[i] = img.ID
		boardIDSet[img.ID] = true
	}

	rels, err := repo.ListRelationshipsAmong(boardImageIDs)
	if err != nil {
		return nil, err
	}

	allGroups, err := repo.ListGroups()
	if err != nil {
		return nil, err
	}
	var groups []GroupInfo
	for _, g := range allGroups {
		memberIDs, err := repo.GroupMemberIDs(g.ID)
		if err != nil {
			return nil, err
		}
		var onBoard []int64
		for _, id := range memberIDs {
			if boardIDSet[id] {
				onBoard = append(onBoard, id)
			}
		}
		if len(onBoard) == 0 {
			continue
		}
		groups = append(groups, GroupInfo{
			ID: g.ID, Name: g.Name, Kind: g.Kind, CoverImageID: g.CoverImageID, MemberIDs: onBoard,
		})
	}

	data := &CanvasData{
		Images:        make([]ImageInfo, len(boardImages)),
		Relationships: make([]RelationshipInfo, len(rels)),
		Groups:        groups,
	}
	for i, img := range boardImages {
		missing := missingByID[img.ID]
		if missingByID == nil {
			_, err := os.Stat(img.FilePath)
			missing = err != nil
		}
		data.Images[i] = ImageInfo{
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
			Missing:        missing,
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
	for i, rel := range rels {
		data.Relationships[i] = RelationshipInfo{
			ID:             rel.ID,
			SourceImageID:  rel.SourceImageID,
			DerivedImageID: rel.DerivedImageID,
			PairingOrder:   rel.PairingOrder,
			CreatedAt:      rel.CreatedAt,
		}
	}
	return data, nil
}

func (s *ImageService) probeSourceDimensions(ctx context.Context, path string) (media.Dimensions, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if s.dimensionProbe != nil {
		return s.dimensionProbe(ctx, path)
	}
	return media.SourceDimensionsContext(ctx, path)
}

// GetImage resolves a single image's info by ID, independent of any board —
// used by the Detail panel (Stage 9) to show an image that isn't a member of
// the currently-loaded board (e.g. reached via a Library/Explorer ctrl/cmd+
// click on an image that lives elsewhere). Wraps the previously-unused
// store.ListImagesByIDs with a single-element slice rather than adding a new
// store-level single-row query.
func (s *ImageService) GetImage(repoPath string, imageID int64) (*ImageInfo, error) {
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		return nil, err
	}
	defer repo.Close()

	img, err := repo.GetImageByID(imageID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("image %d not found", imageID)
		}
		return nil, err
	}

	missing := false
	if _, statErr := os.Stat(img.FilePath); statErr != nil {
		missing = true
	}

	return &ImageInfo{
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
		Missing:        missing,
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
	}, nil
}

// gridPosition assigns a stable, deterministic fallback layout to
// newly-discovered images that have never been manually positioned.
func gridPosition(index int) (float64, float64) {
	const cols = 6
	const cellW, cellH = 190.0, 160.0
	col := index % cols
	row := index / cols
	return float64(col) * cellW, float64(row) * cellH
}
