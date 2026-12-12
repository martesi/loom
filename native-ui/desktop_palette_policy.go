package nativeui

import (
	"slices"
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

func (d *Desktop) paletteEligibilityOnUI() paletteEligibility {
	c := ui.Current()
	if d.closed || d.loading || d.workspace == nil {
		return paletteEligibility{}
	}
	canvasOpen := d.page == canvasPage
	return paletteEligibility{
		ready:           true,
		canvasOpen:      canvasOpen,
		canvasHostReady: canvasOpen && c != nil && d.canFitCanvasOnUI(),
		canvasHasItems:  d.paletteCanvasHasItems(),
		selectedCanvas: canvasOpen && d.workspace.Canvas != nil && d.selectedID > 0 &&
			modeCanvasContains(d.workspace.Canvas, d.workspace.Mode, d.selectedID),
	}
}

func (d *Desktop) paletteActionEligibility(id string, state paletteEligibility) (bool, string) {
	c := ui.Current()
	if !state.ready {
		return false, "Open a repository first."
	}
	if d.inspectorUsesAssetsSelectionOnUI() {
		switch id {
		case "fit-selection", "preview-selection", alignCanvasHorizontal, alignCanvasVertical, arrangeCanvasSelected,
			"reverse-relationship", "remove-relationship", "remove-selected-relationships":
			return false, "Select items on Canvas first."
		}
	}

	switch id {
	case "open-assets", "show-commands", "search-assets":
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
		return d.canNavigateCanvasCameraOnUI(), canvasUnavailableReason(state.canvasOpen, true)
	case "auto-arrange-active":
		if !state.canvasHasItems {
			return false, "There are no placed items."
		}
		if !state.canvasOpen {
			return false, "Open Canvas first."
		}
		if !d.canArrangeOnUI() {
			return false, "Canvas is not ready for arrangement."
		}
		return true, ""
	case "clear-selection":
		return d.hasActiveCanvasWorkspaceSelectionOnUI(), "There is no active selection."
	case "find-in-assets", "locate-selection":
		if !state.selectedCanvas || d.canvasSelectionUsesAssetsOnUI() {
			return false, "Select one Canvas item."
		}
		if _, exists := d.paletteFindAsset(d.selectedID); !exists {
			return false, "The selected Canvas item is not available in Assets."
		}
		return true, ""
	case "go-to-source", "go-to-derived":
		return d.paletteRelationshipTarget(id) > 0, "Select a related image or relationship."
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
		open, pinned := d.canvasDrawers.assetsOpen, d.canvasDrawers.assetsPinned
		if strings.HasSuffix(id, "inspector") {
			open, pinned = d.canvasDrawers.inspectorOpen, d.canvasDrawers.inspectorPinned
		}
		return open && pinned == strings.HasPrefix(id, "unpin-"), "Open the drawer before changing its pin."
	case "toggle-assets":
		return d.canvasDrawersAvailableOnUI(), "Open Canvas first."
	case "close-assets":
		return d.canvasDrawersAvailableOnUI() && d.canvasDrawers.assetsOpen, "Assets is already closed."
	case "open-inspector", "toggle-inspector":
		if d.canvasDrawersAvailableOnUI() && c != nil {
			return true, ""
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
		drawer := d.canvasSelectionUsesAssetsOnUI() || c != nil && d.drawerAssetsVisibleOnUI() && d.canvasDrawers.assetsHandle.FocusWithin()
		if state.canvasOpen && !drawer {
			return state.canvasHasItems, canvasUnavailableReason(true, state.canvasHasItems)
		}
		if drawer && state.canvasHasItems {
			// Reference action stays visible if Canvas has items, but execution
			// still addresses only the active Assets surface.
			return true, ""
		}
		if d.page == assetsPage || drawer {
			_, indices := d.currentVisibleAssetRowsOnUI()
			for range indices {
				return true, ""
			}
		}
		return false, "There are no selectable items."
	case "preview-selection":
		return state.selectedCanvas && len(d.selectedCanvasIDs) == 0 && d.lightboxOpenActionOnUI() != nil, "Select one Canvas item."
	case "fit-selection":
		_, ready := d.fitSelectionViewportOnUI()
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
	case "move-rename-file":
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
		return d.assetLifecycleReadyOnUI() && len(d.paletteCompressionRowsOnUI()) > 0, "Select a non-trashed image Asset."
	case "archive-selection", "unarchive-selection":
		if !d.assetLifecycleReadyOnUI() {
			return false, "Wait for the repository to finish updating."
		}
		archive := id == "archive-selection"
		if d.inspectorUsesAssetsSelectionOnUI() {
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
		if d.inspectorUsesAssetsSelectionOnUI() {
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
		if d.assetFolderMovePendingOnUI() {
			return false, "Wait for the folder move to finish."
		}
		_, path := d.allowedAssetFolderRevealOnUI(d.inspector)
		return path != "", "Select one available file."
	case "copy-original":
		if d.currentClipboardScopeOnUI(true).path == "" || d.clipboardStageDir == "" || d.clipboardCopyPending {
			return false, "Select available files to copy."
		}
		return true, ""
	case "paste-media":
		if _, allowed := d.clipboardPastePositionOnUI(); !allowed {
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

func (d *Desktop) paletteRelationshipTarget(actionID string) int64 {
	if d.workspace == nil || d.workspace.Canvas == nil {
		return 0
	}
	scope := d.inspectorScopeOnUI()
	var edges []int64
	if d.page == canvasPage && !scope.drawer {
		edges = d.selectedCanvasEdges
	}
	var imageID int64
	if len(edges) == 0 && len(scope.ids) == 1 {
		imageID = scope.ids[0]
	} else if len(edges) == 0 {
		return 0
	}
	for _, edge := range d.workspace.Canvas.Relationships {
		if len(edges) != 0 {
			if !slices.Contains(edges, edge.ID) {
				continue
			}
		} else if edge.SourceImageID != imageID && edge.DerivedImageID != imageID {
			continue
		}
		target := edge.DerivedImageID
		if actionID == "go-to-source" {
			target = edge.SourceImageID
		}
		if _, available := d.paletteFindAsset(target); available {
			return target
		}
		return 0
	}
	return 0
}
