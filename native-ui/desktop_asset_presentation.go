package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

type assetBrowsePresentation struct {
	status           assetStatusMode
	pairing          assetPairingFilter
	availability     assetAvailabilityFilter
	tag, folderCount int
	statusVersion    uint64
	search, notice   string
	gallery          bool
	options          assetGalleryOptions
	sort             assetSortOrder
	folder           *assetFolderView
	folderPending    bool
	folderFailed     bool
	saved            assetSavedViewsState
}

type assetDetailsPresentation struct {
	primary           int64
	selectionRevision uint64
	preview           previewPane
	lifecycle, dialog bool
}

func (d *Desktop) assetBrowsePresentationOnUI() assetBrowsePresentation {
	if d.workspace == nil {
		return assetBrowsePresentation{}
	}
	v := assetBrowsePresentation{
		status: d.assetStatus, statusVersion: d.assetStatusVersion, pairing: d.pairingFilter, availability: d.availabilityFilter,
		tag: d.currentAssetTagKey(), search: d.assetSearch, notice: d.filterNotice,
		gallery: d.assetGallery, options: d.galleryOptions, sort: d.assetSort, folder: d.assetFolder, saved: d.assetViews,
	}
	if v.folder != nil {
		v.folderPending, v.folderFailed, v.folderCount = v.folder.pending, v.folder.failed, len(v.folder.rows)
	}
	v.saved.views = slices.Clone(v.saved.views)
	v.saved.tags = slices.Clone(v.saved.tags)
	// Editing the name does not replace its mounted input.
	v.saved.name = ""
	return v
}

func (d *Desktop) assetDetailsPresentationOnUI() assetDetailsPresentation {
	if d.page != assetsPage {
		return assetDetailsPresentation{}
	}
	return assetDetailsPresentation{primary: d.selectedID, selectionRevision: d.paletteContextRevision, preview: previewPane{Bitmap: d.previewBitmap, Status: d.previewStatus},
		lifecycle: d.assetLifecycleReadyOnUI(), dialog: d.trashConfirmation != nil}
}

func (d *Desktop) currentAssetViewActions(base workspaceActions, theme *ui.Theme) workspaceActions {
	base.AssetStatus, base.PairingFilter, base.AvailabilityFilter = d.assetStatus, d.pairingFilter, d.availabilityFilter
	base.TagFilterCatalog, base.TagFilterKey = d.currentAssetTagCatalog(), d.currentAssetTagKey()
	base.SetAssetStatus = desktopOnUI(d, d.assetStatusActionOnUI())
	base.SetPairingFilter = desktopOnUI(d, d.pairingFilterActionOnUI())
	base.SetAvailabilityFilter = desktopOnUI(d, d.availabilityFilterActionOnUI())
	base.SetTagFilter = desktopOnUI(d, d.tagFilterActionOnUI())
	base.ClearAssetFilters = d.assetUIAction(d.clearAssetFiltersActionOnUI())
	base.AssetGallery, base.AssetSearch, base.GalleryOptions = d.assetGallery, d.assetSearch, d.galleryOptions
	base.AssetSort, base.AssetOrder, base.AssetOrderStatus = d.assetSort, d.assetOrder, d.assetOrderStatus
	base.UndatedAssetCount, base.FilterNotice = d.undatedAssetCount, d.filterNotice
	base.SetAssetSort = desktopOnUI(d, d.assetSortActionOnUI())
	base.AssetFolder = d.assetFolder
	base.AssetFolderDrop = d.assetFolderDropActionOnUI(theme)
	base.AssetFolderMoveNotice = d.assetFolderMoveNoticeOnUI()
	base.RevealAssetID = d.assetFolderRevealFocusIDOnUI()
	base.ChangeAssetFolder = desktopOnUI(d, d.changeAssetFolderOnUI)
	base.NewAssetFolder = d.assetUIAction(d.newAssetFolderActionOnUI())
	base.ShowAllAssets = d.assetUIAction(d.showAllAssetsOnUI)
	base.SelectAllAssets = d.assetUIAction(func() { d.selectAllActiveSurfaceOnUI() })
	base.SetAssetGallery = desktopOnUI(d, d.setAssetGalleryOnUI)
	if d.page == assetsPage {
		workspace, folder, generation, status := d.workspace, d.assetFolder, d.generation, d.assetStatusVersion
		base.ClickAssetListRow = func(id int64, mods ui.Modifiers) {
			d.runOnUI(func() {
				if d.page == assetsPage && !d.closed && !d.loading && d.lightbox == nil && !d.modeReconciliationRequired &&
					d.workspace == workspace && d.assetFolder == folder && d.generation == generation && d.assetStatusVersion == status {
					d.clickAssetListRowOnUI(id, mods)
				}
			})
		}
		base.SetAssetsPosters = d.assetsPosterDemandActionOnUI()
	}
	base.SetAssetSearch = desktopOnUI(d, d.setAssetSearchOnUI)
	base.SetGalleryOptions = desktopOnUI(d, func(options assetGalleryOptions) { d.galleryOptions = options })
	base.SelectAsset = desktopOnUI(d, d.selectAssetActionOnUI())
	base.OpenLightbox = desktopOnUI(d, d.lightboxOpenActionOnUI())
	base.OpenInspector = d.assetUIAction(d.inspectorActionOnUI())
	base.NavigateAsset = desktopOnUI(d, d.relationshipNavigationActionOnUI())
	base.UpdateTrash, base.PurgeTrash, base.RetryTrashCleanup = nil, nil, nil
	target := trashAssetsAction
	if d.trashViewOnUI() {
		target = restoreAssetsAction
	}
	if len(d.trashTargetsOnUI(target)) > 0 {
		base.UpdateTrash = d.assetUIAction(func() { d.requestTrashActionOnUI(target) })
	}
	if len(d.trashTargetsOnUI(purgeAssetsAction)) > 0 {
		base.PurgeTrash = d.assetUIAction(func() { d.requestTrashActionOnUI(purgeAssetsAction) })
	}
	if d.assetLifecycleReadyOnUI() && len(d.workspace.PendingTrashCleanup) > 0 {
		base.RetryTrashCleanup = d.assetUIAction(d.requestTrashCleanupOnUI)
	}
	base.BatchTrash = d.assetListTrashActionOnUI(target)
	base.BatchTrash.run = d.assetUIAction(base.BatchTrash.run)
	base.AssetViews = d.assetSavedViewActionsOnUI()
	base.AssetViews.Toggle = d.assetUIAction(base.AssetViews.Toggle)
	base.AssetViews.Load = d.assetUIAction(base.AssetViews.Load)
	base.AssetViews.Save = d.assetUIAction(base.AssetViews.Save)
	base.AssetViews.Delete = d.assetUIAction(base.AssetViews.Delete)
	base.AssetViews.Apply = desktopOnUI(d, base.AssetViews.Apply)
	return base
}

func (d *Desktop) assetUIAction(fn func()) func() {
	if fn == nil {
		return nil
	}
	return func() { d.runOnUI(fn) }
}
