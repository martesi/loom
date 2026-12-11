package nativeui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) currentCanvasMode() string {
	if d.workspace == nil {
		return string(workspaceToolbarView)
	}
	return normalizeCanvasMode(d.workspace.Mode)
}

func paletteModeDisabledReason(id string) string {
	switch paletteCapabilityForAction(id) {
	case paletteCapabilityRelationship:
		return "Relationship changes are disabled in View mode."
	case paletteCapabilityGeometry:
		return "Canvas geometry changes are disabled in View mode."
	case paletteCapabilityCanvasDrop:
		return "Canvas drops are disabled in View mode."
	default:
		return "This command is disabled in View mode."
	}
}

type paletteCapability uint8

const (
	paletteCapabilityNone paletteCapability = iota
	paletteCapabilityRelationship
	paletteCapabilityGeometry
	paletteCapabilityCanvasDrop
)

var paletteActionCapabilities = map[string]paletteCapability{
	// Native-only navigation actions are explicitly allowed in both modes.
	"open-canvas":                   paletteCapabilityNone,
	"recent-repositories":           paletteCapabilityNone,
	"auto-arrange-active":           paletteCapabilityGeometry,
	"auto-arrange-selection":        paletteCapabilityGeometry,
	"align-horizontal":              paletteCapabilityGeometry,
	"align-vertical":                paletteCapabilityGeometry,
	"remove-selected-relationships": paletteCapabilityRelationship,
	"reverse-relationship":          paletteCapabilityRelationship,
	"remove-relationship":           paletteCapabilityRelationship,
	"paste-media":                   paletteCapabilityNone, // View imports to Assets without placing on Canvas.
	"place-media":                   paletteCapabilityCanvasDrop,
	"create-relationship":           paletteCapabilityRelationship,
	"unlink-relationship":           paletteCapabilityRelationship,
}

func paletteCapabilityForAction(id string) paletteCapability {
	return paletteActionCapabilities[id]
}

func paletteActionAllowedInMode(id, mode string) bool {
	if mode != string(workspaceToolbarView) || id == "auto-arrange-active" {
		return true
	}
	return paletteCapabilityForAction(id) == paletteCapabilityNone
}

type paletteEligibility struct {
	ready                                                       bool
	canvasOpen, canvasHostReady, canvasHasItems, selectedCanvas bool
}

func (d *Desktop) paletteEligibilityOnUI(c *ui.Context) paletteEligibility {
	if d.closed || d.loading || d.workspace == nil {
		return paletteEligibility{}
	}
	canvasOpen := d.page == canvasPage
	return paletteEligibility{
		ready:           true,
		canvasOpen:      canvasOpen,
		canvasHostReady: canvasOpen && c != nil && d.canFitCanvasOnUI(c),
		canvasHasItems:  d.paletteCanvasHasItems(),
		selectedCanvas: canvasOpen && d.workspace.Canvas != nil && d.selectedID > 0 &&
			modeCanvasContains(d.workspace.Canvas, d.workspace.Mode, d.selectedID),
	}
}

func (d *Desktop) paletteActionEligibility(c *ui.Context, id string, state paletteEligibility) (bool, string) {
	if !state.ready {
		return false, "Open a repository first."
	}
	if d.drawerOwnsAssetSelectionOnUI() {
		switch id {
		case "fit-selection", alignCanvasHorizontal, alignCanvasVertical, arrangeCanvasSelected,
			"reverse-relationship", "remove-relationship", "remove-selected-relationships":
			return false, "Select items on Canvas first."
		}
	}

	switch id {
	case "open-assets", "open-canvas", "recent-repositories", "show-commands", "search-assets":
		return true, ""
	case "switch-repository":
		return d.owner != nil && d.dispatcher != nil, "Repository switching is unavailable in this window."
	case "open-settings", "open-appearance-settings":
		if d.dispatcher == nil {
			return false, "Settings are unavailable in this window."
		}
		return true, ""
	case "open-prompt-library":
		if d.dispatcher == nil {
			return false, "Prompt Library is unavailable in this window."
		}
		return true, ""
	case "show-shortcuts":
		return true, ""
	case "fit-all":
		return state.canvasHostReady, canvasUnavailableReason(state.canvasOpen, state.canvasHasItems)
	case "reset-zoom", "zoom-in", "zoom-out":
		return d.canNavigateCanvasCameraOnUI(c), canvasUnavailableReason(state.canvasOpen, true)
	case "auto-arrange-active":
		if !state.canvasHasItems {
			return false, "There are no placed items."
		}
		if !state.canvasOpen {
			return false, "Open Canvas first."
		}
		if !d.canArrangeOnUI(c) {
			return false, "Canvas is not ready for arrangement."
		}
		return true, ""
	case "clear-selection":
		if d.drawerOwnsAssetSelectionOnUI() {
			return len(d.canvasDrawers.assetsSelection) != 0, "There is no active Assets selection."
		}
		return d.hasCanvasSelectionOnUI(), "There is no active Canvas selection."
	case "find-in-assets", "locate-selection":
		if !state.selectedCanvas {
			return false, "Select one Canvas item."
		}
		if _, exists := d.paletteFindAsset(d.selectedID); !exists {
			return false, "The selected Canvas item is not available in Assets."
		}
		return true, ""
	case "go-to-source", "go-to-derived":
		if !state.selectedCanvas {
			return false, "Select one Canvas item."
		}
		_, reason := d.paletteRelationshipTarget(id, d.selectedID)
		return reason == "", reason
	case "rescan-repository":
		if d.paletteRescanPending {
			return false, "Rescan already in progress."
		}
		if d.assetLifecycleCommandID != 0 {
			return false, "Asset update already in progress."
		}
		if d.dispatcher == nil {
			return false, "Repository rescan is unavailable in this window."
		}
		return true, ""
	case "pin-assets", "unpin-assets", "pin-inspector", "unpin-inspector":
		if !d.canvasDrawersAvailableOnUI() {
			return false, "Open Canvas first."
		}
		pinned := d.canvasDrawers.assetsPinned
		if strings.HasSuffix(id, "inspector") {
			pinned = d.canvasDrawers.inspectorPinned
		}
		return pinned == strings.HasPrefix(id, "unpin-"), "The drawer is already in this state."
	case "toggle-assets":
		return d.canvasDrawersAvailableOnUI(), "Open Canvas first."
	case "close-assets":
		return d.canvasDrawersAvailableOnUI() && d.canvasDrawers.assetsOpen, "Assets is already closed."
	case "open-inspector", "toggle-inspector":
		if d.canvasDrawersAvailableOnUI() && c != nil {
			width, _ := c.Size()
			if width >= canvasDrawerMinWidth {
				return true, ""
			}
		}
		if d.inspectorScopeOnUI().path == "" {
			return false, "Select available assets."
		}
		return true, ""
	case "add-tag", "save-prompt":
		if d.inspectorScopeOnUI().path == "" {
			return false, "Select available assets."
		}
		return true, ""
	case "close-inspector":
		return d.canvasDrawersAvailableOnUI() && d.canvasDrawers.inspectorOpen || d.inspectorModalOnUI(), "Inspector is already closed."
	case "toggle-focus-canvas":
		return d.canToggleFocusCanvasOnUI(), "Open Canvas first."
	case "import-media":
		if d.mediaPickerPending || !d.mediaPickerReadyOnUI() {
			return false, "The native file picker is not ready."
		}
		return true, ""
	case "show-all-assets", "show-folders", "assets-gallery-view", "assets-list-view", "focus-asset-search":
		if id == "show-folders" && (d.dispatcher == nil || d.assetLifecycleCommandID != 0) {
			return false, "Folder browsing is unavailable during this operation."
		}
		return true, ""
	case "assets-gallery-smaller", "assets-gallery-larger":
		return true, ""
	case "select-all-canvas":
		return state.canvasOpen && state.canvasHasItems, canvasUnavailableReason(state.canvasOpen, state.canvasHasItems)
	case "select-all":
		drawer := d.drawerOwnsAssetSelectionOnUI() || c != nil && d.drawerAssetsVisibleOnUI() && d.canvasDrawers.assetsHandle.FocusWithin(c)
		if state.canvasOpen && !drawer {
			return state.canvasHasItems, canvasUnavailableReason(true, state.canvasHasItems)
		}
		if d.page == assetsPage || drawer {
			_, indices := d.currentVisibleAssetRowsOnUI()
			for range indices {
				return true, ""
			}
		}
		return false, "There are no selectable items."
	case "fit-selection":
		_, ready := d.fitSelectionViewportOnUI(c)
		return ready, "Select a Canvas item when the Canvas is ready."
	case alignCanvasHorizontal, alignCanvasVertical:
		if !d.canvasSelectionGeometryReadyOnUI() || len(d.selectedCanvasIDs) == 0 {
			return false, "Select at least two Canvas items in Edit mode."
		}
		return true, ""
	case arrangeCanvasSelected:
		if !d.canvasSelectionGeometryReadyOnUI() {
			return false, "Select a Canvas item in Edit mode."
		}
		return true, ""
	case "preview-selection":
		if d.dispatcher == nil || d.selectedID <= 0 || d.hasMultipleAssetListRowsOnUI() || state.canvasOpen && !state.selectedCanvas {
			return false, "Select one available image."
		}
		if _, exists := lightboxAsset(d.workspace, d.selectedID); exists {
			return true, ""
		}
		return false, "Select one available image."
	case "move-rename-file", "move-file":
		if id == "move-file" && !service.InspectorMoveSupported() {
			return false, "Move is available on Windows and Linux."
		}
		scope := d.inspectorScopeOnUI()
		if len(scope.ids) != 1 || !d.inspectorFileSelectionReadyOnUI() {
			return false, "Select one available file."
		}
		var asset service.LibraryRow
		if scope.folder != nil {
			for _, row := range scope.folder.rows {
				if row.ID == scope.ids[0] {
					asset = row
					break
				}
			}
		} else {
			asset, _ = lightboxAsset(d.workspace, scope.ids[0])
		}
		if asset.Missing || asset.FilePath == "" {
			return false, "Select one available file."
		}
		return true, ""
	case "compress-selection":
		scope, _ := d.assetFolderRevealTargetOnUI()
		if _, ready := d.inspectorCompressionAssetOnUI(scope); !ready {
			return false, "Select one available image or video that supports compression."
		}
		return true, ""
	case "show-in-file-manager":
		if d.revealInFileManager == nil {
			return false, "The system file manager is unavailable in this window."
		}
		if _, path := d.assetFolderRevealTargetOnUI(); path == "" {
			return false, "Select one available file."
		}
		return true, ""
	case "archive-selection", "unarchive-selection":
		if !d.assetLifecycleReadyOnUI() {
			return false, "Wait for the repository to finish updating."
		}
		archive := id == "archive-selection"
		if d.drawerOwnsAssetSelectionOnUI() {
			if d.drawerAssetLifecycleRequestOnUI(id) != nil {
				return true, ""
			}
		} else if len(d.archiveTargetsOnUI(archive)) != 0 {
			return true, ""
		}
		if archive {
			return false, "Select an unarchived Asset."
		}
		return false, "Select an archived Asset."
	case trashAssetsAction, restoreAssetsAction, purgeAssetsAction:
		if id != purgeAssetsAction && d.drawerOwnsAssetSelectionOnUI() {
			return d.drawerAssetLifecycleRequestOnUI(id) != nil, "Select applicable assets in the Assets drawer."
		}
		if len(d.trashTargetsOnUI(id)) != 0 {
			return true, ""
		}
		if id == purgeAssetsAction && len(d.trashTargetsOnUI(restoreAssetsAction)) != 0 {
			return false, "Loom cannot verify every selected Trash file. Review them manually."
		}
		return false, "Select an applicable asset in Assets."
	case "reverse-relationship", "remove-relationship":
		_, ready := d.selectedCanvasRelationshipOnUI(d.canvasWorkspaceScopeOnUI())
		return ready, "Select one Canvas relationship."
	case "remove-selected-relationships":
		return d.canUnlinkSelectedCanvasEdgesOnUI(d.canvasWorkspaceScopeOnUI()), "Select Canvas relationships in Edit mode."
	case "show-in-folders":
		_, path := d.assetFolderRevealTargetOnUI()
		if d.assetFolderMovePendingOnUI() {
			return false, "Wait for the folder move to finish."
		}
		return path != "" && d.inspector == nil && d.assetFolderReveal == nil, "Select one available file outside Inspector."
	case "copy-original":
		if d.currentClipboardScopeOnUI(true).path == "" || d.clipboardStageDir == "" || d.clipboardCopyPending {
			return false, "Select available files to copy."
		}
		return true, ""
	case "paste-media":
		if _, allowed := d.clipboardPastePositionOnUI(c); !allowed {
			return false, "Open a ready repository to paste files."
		}
		return true, ""
	case "copy-converted":
		return false, "No media converter is installed."
	case "undo", "redo":
		return d.repositoryHistoryReadyOnUI(), "Wait for the repository to finish updating."
	default:
		return false, "This command is not available in the native preview."
	}
}

func canvasUnavailableReason(canvasOpen, canvasHasItems bool) string {
	if !canvasOpen {
		return "Open Canvas first."
	}
	if !canvasHasItems {
		return "There are no placed items."
	}
	return "Canvas is not mounted or its bounds are invalid."
}

func (d *Desktop) paletteCanvasHasItems() bool {
	width := d.workspace.CanvasLayoutWidth
	if width <= 0 {
		width = d.workspace.SampledCanvasLayoutWidth
	}
	if width <= 0 {
		width = 1200
	}
	return d.workspace.hasCanvasWorldBox(d.workspace.Mode, width, workspaceCanvasGroupSpacing(d.workspace))
}

func (d *Desktop) paletteFindAsset(id int64) (bool, bool) {
	if d.workspace == nil || id <= 0 {
		return false, false
	}
	for _, row := range d.workspace.Assets {
		if row.ID == id {
			return false, !row.Trashed
		}
	}
	for _, row := range d.workspace.ArchivedAssets {
		if row.ID == id {
			return true, !row.Trashed
		}
	}
	return false, false
}

func (d *Desktop) paletteRelationshipTarget(actionID string, selectedID int64) (int64, string) {
	if d.workspace == nil || d.workspace.Canvas == nil {
		return 0, "Open Canvas first."
	}
	var relationships []int64
	switch actionID {
	case "go-to-source":
		for _, relationship := range d.workspace.relations.sources[selectedID] {
			relationships = append(relationships, relationship.SourceImageID)
		}
	case "go-to-derived":
		for _, relationship := range d.workspace.relations.derived[selectedID] {
			relationships = append(relationships, relationship.DerivedImageID)
		}
	}
	if len(relationships) == 0 {
		return 0, fmt.Sprintf("The selected item has no %s asset.", strings.TrimPrefix(actionID, "go-to-"))
	}
	if len(relationships) != 1 {
		return 0, "The selected item has more than one matching relationship."
	}
	target := relationships[0]
	archived, available := d.paletteFindAsset(target)
	if !available || archived {
		return 0, "The related asset is archived, trashed, or unavailable."
	}
	return target, ""
}
