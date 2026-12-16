package nativeui

import (
	"context"
	"fmt"
	"math"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

type WorkspaceData struct {
	openRecentWarning        error
	nativeMediaImport        *nativeMediaImportResult
	Repository               repoapp.Repository
	Assets                   []service.LibraryRow // Active snapshot; keep this source active-only for the palette.
	ArchivedAssets           []service.LibraryRow
	TrashedAssets            []service.LibraryRow
	allAssets                []service.LibraryRow // build only when the mixed Assets view is in use
	PendingTrashCleanup      []int64
	Canvas                   *service.CanvasData
	Viewport                 service.Viewport
	ViewportSaved            bool
	Mode                     string
	LayoutWidthSetting       string  // Configured setting for future View layouts.
	CanvasLayoutWidth        float64 // Committed width for the active projection; zero means auto.
	SampledCanvasLayoutWidth float64 // Session-local auto width, not a committed projection setting.
	ConfiguredGroupSpacing   float64 // Persisted setting for future Arrange or View operations.
	GroupSpacing             float64 // Committed spacing used by the active projection.
	relations                relationshipIndex
	canvasProjection         canvasWorldProjection
	canvasEditPoses          map[int64]canvasEditPose
	restoredView             bool
	restoredEdit             map[int64]bool
}

// LoadWorkspace uses Loom's existing SQLite-backed repository services. It
// discovers assets and reads canvas state without fabricating rows. Loading is
// not database-read-only: LoadCanvas may register files, fill missing image
// dimensions, and purge expired trash.
func LoadWorkspace(repository repoapp.Repository) (*WorkspaceData, error) {
	return LoadWorkspaceContext(context.Background(), repository)
}

// LoadWorkspaceContext loads canvas, active and archived Assets, and viewport
// state. The same context bounds Canvas discovery and asset listing.
func LoadWorkspaceContext(ctx context.Context, repository repoapp.Repository) (*WorkspaceData, error) {
	return loadWorkspaceContext(ctx, repository, service.ListImagesContext, (&service.ImageService{}).GetViewport)
}

// readRegisteredWorkspace refreshes metadata without discovery or Trash cleanup.
func readRegisteredWorkspace(ctx context.Context, repository repoapp.Repository) (*WorkspaceData, error) {
	repo, err := store.OpenReadOnly(ctx, repository.Path)
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	return loadWorkspaceContextWithSettings(
		ctx, repository, service.ReadLibraryImagesContext,
		func(string) (*service.Viewport, error) { return nil, nil }, // The live camera is retained.
		func(_, key string) (string, error) { return repo.GetSetting(key) },
		func(path string) (*service.CanvasData, error) { return readCanvasWithLayout(ctx, path) },
	)
}

func (data *WorkspaceData) assetSnapshot(status assetStatusMode) []service.LibraryRow {
	if data == nil {
		return nil
	}
	switch status {
	case assetStatusArchived:
		return data.ArchivedAssets
	case assetStatusTrashed:
		return data.TrashedAssets
	case assetStatusAll:
		return data.allAssets
	}
	return data.Assets
}

// The three status snapshots are disjoint. Build the mixed list once per
// catalog change, rather than copying every row on every Assets frame.
func (data *WorkspaceData) prepareAllAssetsOnUI() {
	if data.allAssets == nil {
		data.allAssets = make([]service.LibraryRow, 0, len(data.Assets)+len(data.ArchivedAssets)+len(data.TrashedAssets))
		data.allAssets = append(data.allAssets, data.Assets...)
		data.allAssets = append(data.allAssets, data.ArchivedAssets...)
		data.allAssets = append(data.allAssets, data.TrashedAssets...)
	}
}

type workspaceAssetLister func(context.Context, string, service.LibraryQuery) ([]service.LibraryRow, error)

type workspaceViewportGetter func(string) (*service.Viewport, error)

func loadWorkspaceContext(
	ctx context.Context,
	repository repoapp.Repository,
	listAssets workspaceAssetLister,
	getViewport workspaceViewportGetter,
) (*WorkspaceData, error) {
	return loadWorkspaceContextWithSettings(ctx, repository, listAssets, getViewport, (&service.SettingsService{}).Get,
		func(path string) (*service.CanvasData, error) {
			return loadCanvasWithLayoutContext(ctx, path)
		})
}

type workspaceSettingGetter func(string, string) (string, error)

func loadWorkspaceContextWithSettings(
	ctx context.Context,
	repository repoapp.Repository,
	listAssets workspaceAssetLister,
	getViewport workspaceViewportGetter,
	getSetting workspaceSettingGetter,
	getCanvas func(string) (*service.CanvasData, error),
) (*WorkspaceData, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	canvas, err := getCanvas(repository.Path)
	if err != nil {
		return nil, fmt.Errorf("load canvas: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	assets, err := listAssets(ctx, repository.Path, service.LibraryQuery{Status: "active"})
	if err != nil {
		return nil, fmt.Errorf("load assets: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	archivedAssets, err := listAssets(ctx, repository.Path, service.LibraryQuery{Status: "archived"})
	if err != nil {
		return nil, fmt.Errorf("load archived assets: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	trashedAssets, err := listAssets(ctx, repository.Path, service.LibraryQuery{Status: "trashed", IncludeTrashPurgeTargets: true})
	if err != nil {
		return nil, fmt.Errorf("load Trash: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pendingCleanup, err := service.PendingTrashCleanup(ctx, repository.Path)
	if err != nil {
		return nil, fmt.Errorf("load pending Trash cleanup: %w", err)
	}
	viewport, err := getViewport(repository.Path)
	if err != nil {
		return nil, fmt.Errorf("load canvas camera: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	viewportSaved := viewport != nil && validViewport(*viewport)
	if !viewportSaved {
		viewport = &service.Viewport{Zoom: 1}
	}
	projection, err := loadWorkspaceProjection(ctx, repository.Path, getSetting)
	if err != nil {
		return nil, err
	}
	data := &WorkspaceData{
		Repository: repository, Assets: assets, ArchivedAssets: archivedAssets,
		TrashedAssets: trashedAssets, PendingTrashCleanup: pendingCleanup, Canvas: canvas, Viewport: *viewport, ViewportSaved: viewportSaved,
		Mode: projection.mode, LayoutWidthSetting: projection.layoutWidth, CanvasLayoutWidth: projection.canvasLayoutWidth,
		ConfiguredGroupSpacing: projection.configuredGroupSpacing,
		GroupSpacing:           projection.groupSpacing,
		restoredView:           projection.savedView,
	}
	if projection.mode == string(workspaceToolbarEdit) {
		data.restoredEdit = restoredLooseEditIDs(canvas)
	}
	data.relations = buildRelationshipIndex(canvas, assets)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

type workspaceProjection struct {
	mode, layoutWidth                                       string
	savedView                                               bool
	canvasLayoutWidth, configuredGroupSpacing, groupSpacing float64
}

func loadWorkspaceProjection(ctx context.Context, path string, getSetting workspaceSettingGetter) (workspaceProjection, error) {
	modeValue, err := getSetting(path, canvasModeSetting)
	if err != nil {
		return workspaceProjection{}, fmt.Errorf("load canvas mode: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return workspaceProjection{}, err
	}
	layoutWidth, canvasLayoutWidth, err := loadWorkspaceCanvasLayoutWidth(
		path, normalizeCanvasMode(modeValue), getSetting,
	)
	if err != nil {
		return workspaceProjection{}, fmt.Errorf("load canvas layout width: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return workspaceProjection{}, err
	}
	configuredGroupSpacing, err := getSetting(path, arrangeGroupSpacingSetting)
	if err != nil {
		return workspaceProjection{}, fmt.Errorf("load canvas group spacing: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return workspaceProjection{}, err
	}
	persistedGroupSpacing, err := getSetting(path, canvasProjectionGroupSpacingSetting)
	if err != nil {
		return workspaceProjection{}, fmt.Errorf("load canvas projection group spacing: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return workspaceProjection{}, err
	}
	legacyGroupSpacing, err := getSetting(path, canvasLegacyGroupSpacingSetting)
	if err != nil {
		return workspaceProjection{}, fmt.Errorf("load legacy canvas group spacing: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return workspaceProjection{}, err
	}
	groupSpacing := parseArrangeGroupSpacing(configuredGroupSpacing)
	if validPersistedCanvasProjectionGroupSpacing(persistedGroupSpacing) {
		groupSpacing = persistedCanvasProjectionGroupSpacing(persistedGroupSpacing)
	} else if legacyGroupSpacing != "" {
		groupSpacing = parseArrangeGroupSpacing(legacyGroupSpacing)
	}
	return workspaceProjection{
		mode: normalizeCanvasMode(modeValue), layoutWidth: layoutWidth, canvasLayoutWidth: canvasLayoutWidth,
		savedView:              modeValue == string(workspaceToolbarView),
		configuredGroupSpacing: parseArrangeGroupSpacing(configuredGroupSpacing), groupSpacing: groupSpacing,
	}, nil
}

func loadWorkspaceCanvasLayoutWidth(
	path string,
	mode string,
	getSetting workspaceSettingGetter,
) (configured string, width float64, err error) {
	configured, err = getSetting(path, arrangeLayoutWidthSetting)
	if err != nil {
		return "", 0, err
	}
	if normalizeCanvasMode(mode) != string(workspaceToolbarView) {
		return configured, 0, nil
	}
	persisted, err := getSetting(path, canvasViewLayoutWidthSetting)
	if err != nil {
		return "", 0, err
	}
	width = parseCanvasLayoutWidth(persisted)
	if width == 0 {
		legacy, err := getSetting(path, canvasLegacyViewLayoutWidthSetting)
		if err != nil {
			return "", 0, err
		}
		if legacy != "" {
			width = parseCanvasLayoutWidth(legacy)
		} else {
			// Older repositories stored the active View projection in the
			// configured layout-width setting. Keep it readable until a new
			// projection width is committed separately.
			width = parseCanvasLayoutWidth(configured)
		}
	}
	return configured, width, nil
}

func normalizeCanvasMode(value string) string {
	if value == string(workspaceToolbarEdit) {
		return string(workspaceToolbarEdit)
	}
	return string(workspaceToolbarView)
}

func validViewport(viewport service.Viewport) bool {
	return !math.IsNaN(viewport.X) && !math.IsInf(viewport.X, 0) &&
		!math.IsNaN(viewport.Y) && !math.IsInf(viewport.Y, 0) &&
		!math.IsNaN(viewport.Zoom) && !math.IsInf(viewport.Zoom, 0) && viewport.Zoom > 0
}
