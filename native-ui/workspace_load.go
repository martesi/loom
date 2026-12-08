package nativeui

import (
	"context"
	"fmt"
	"math"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type WorkspaceData struct {
	nativeMediaImport        *nativeMediaImportResult
	Repository               repoapp.Repository
	Assets                   []service.LibraryRow // Active snapshot; keep this source active-only for the palette.
	ArchivedAssets           []service.LibraryRow
	TrashedAssets            []service.LibraryRow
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
}

// LoadWorkspace uses Loom's existing SQLite-backed repository services. It
// discovers assets and reads canvas state without fabricating rows. Loading is
// not database-read-only: LoadCanvas may register files, fill missing image
// dimensions, and purge expired trash.
func LoadWorkspace(repository repoapp.Repository) (*WorkspaceData, error) {
	return LoadWorkspaceContext(context.Background(), repository)
}

// LoadWorkspaceContext loads canvas, active and archived Assets, and viewport
// state while stopping between non-context service stages.
func LoadWorkspaceContext(ctx context.Context, repository repoapp.Repository) (*WorkspaceData, error) {
	return loadWorkspaceContextWithSettings(
		ctx, repository, service.ListImagesContext, (&service.ImageService{}).GetViewport,
		(&service.SettingsService{}).Get, loadCanvasWithLayout,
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
	}
	return data.Assets
}

type workspaceAssetLister func(context.Context, string, service.LibraryQuery) ([]service.LibraryRow, error)

type workspaceViewportGetter func(string) (*service.Viewport, error)

func loadWorkspaceContext(
	ctx context.Context,
	repository repoapp.Repository,
	listAssets workspaceAssetLister,
	getViewport workspaceViewportGetter,
) (*WorkspaceData, error) {
	return loadWorkspaceContextWithSettings(ctx, repository, listAssets, getViewport, (&service.SettingsService{}).Get, loadCanvasWithLayout)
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
	modeValue, err := getSetting(repository.Path, canvasModeSetting)
	if err != nil {
		return nil, fmt.Errorf("load canvas mode: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	layoutWidth, canvasLayoutWidth, err := loadWorkspaceCanvasLayoutWidth(
		repository.Path, normalizeCanvasMode(modeValue), getSetting,
	)
	if err != nil {
		return nil, fmt.Errorf("load canvas layout width: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	configuredGroupSpacing, err := getSetting(repository.Path, arrangeGroupSpacingSetting)
	if err != nil {
		return nil, fmt.Errorf("load canvas group spacing: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	persistedGroupSpacing, err := getSetting(repository.Path, canvasProjectionGroupSpacingSetting)
	if err != nil {
		return nil, fmt.Errorf("load canvas projection group spacing: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	legacyGroupSpacing, err := getSetting(repository.Path, canvasLegacyGroupSpacingSetting)
	if err != nil {
		return nil, fmt.Errorf("load legacy canvas group spacing: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	groupSpacing := parseArrangeGroupSpacing(configuredGroupSpacing)
	if validPersistedCanvasProjectionGroupSpacing(persistedGroupSpacing) {
		groupSpacing = persistedCanvasProjectionGroupSpacing(persistedGroupSpacing)
	} else if legacyGroupSpacing != "" {
		groupSpacing = parseArrangeGroupSpacing(legacyGroupSpacing)
	}
	data := &WorkspaceData{
		Repository: repository, Assets: assets, ArchivedAssets: archivedAssets,
		TrashedAssets: trashedAssets, PendingTrashCleanup: pendingCleanup, Canvas: canvas, Viewport: *viewport, ViewportSaved: viewportSaved,
		Mode: normalizeCanvasMode(modeValue), LayoutWidthSetting: layoutWidth, CanvasLayoutWidth: canvasLayoutWidth,
		ConfiguredGroupSpacing: parseArrangeGroupSpacing(configuredGroupSpacing),
		GroupSpacing:           groupSpacing,
	}
	data.relations = buildRelationshipIndex(canvas, assets)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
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
