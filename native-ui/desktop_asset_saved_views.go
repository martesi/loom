package nativeui

import (
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"

	"loom/internal/service"
)

type assetSavedViewsState struct {
	session            uint64
	open, loaded, busy bool
	views              []assetSavedView
	tags               []service.TagInfo
	selected           string
	name               string
	feedback           string
}

type assetSavedViewActions struct {
	State                      *assetSavedViewsState
	Toggle, Load, Save, Delete func()
	Apply                      func(assetSavedView)
}

func (d *Desktop) assetSavedViewActionsOnUI() assetSavedViewActions {
	if d.closed || d.loading || d.workspace == nil || d.dispatcher == nil || d.assetFolder != nil {
		return assetSavedViewActions{}
	}
	if d.assetViews.session != d.repositorySessionID {
		d.assetViews = assetSavedViewsState{session: d.repositorySessionID}
	}
	s := &d.assetViews
	return assetSavedViewActions{
		State: s,
		Toggle: func() {
			s.open = !s.open
			if s.open && !s.loaded {
				d.loadAssetSavedViewsOnUI()
			}
		},
		Load:   d.loadAssetSavedViewsOnUI,
		Save:   d.saveCurrentAssetViewOnUI,
		Delete: d.deleteAssetSavedViewOnUI,
		Apply:  d.applyAssetSavedViewOnUI,
	}
}

func (d *Desktop) startAssetSavedViewsWorkOnUI(work func(string) func(*assetSavedViewsState)) {
	s := &d.assetViews
	if s.busy || d.workspace == nil {
		return
	}
	s.busy, s.feedback = true, ""
	session, path := d.repositorySessionID, d.workspace.Repository.Path
	dispatcher := d.dispatcher
	if !d.enqueueSettingsOperationOnUI(settingsQueueOperation{assetViews: func() {
		apply := work(path)
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				if d.closed || d.workspace == nil || d.repositorySessionID != session || d.workspace.Repository.Path != path {
					return
				}
				s.busy = false
				apply(s)
				d.deferUIEffect(dispatcher.Invalidate)
			})
		})
	}}) {
		s.busy = false
		s.feedback = "Saved views are not available while the window closes."
	}
}

func (d *Desktop) loadAssetSavedViewsOnUI() {
	get := d.settingsGet
	if get == nil {
		get = (&service.SettingsService{}).Get
	}
	d.startAssetSavedViewsWorkOnUI(func(path string) func(*assetSavedViewsState) {
		raw, err := get(path, savedAssetViewsKey)
		var views []assetSavedView
		if err == nil {
			views, err = parseSavedAssetViews(raw)
		}
		var tags []service.TagInfo
		if err == nil && slices.ContainsFunc(views, func(view assetSavedView) bool { return view.TagID > 0 }) {
			tags, err = (&service.TagService{}).ListTags(path)
		}
		if err != nil {
			slog.Warn("load_asset_saved_views", "error", err)
		}
		return func(s *assetSavedViewsState) {
			if err != nil {
				s.feedback = "Saved views could not be loaded."
				return
			}
			s.loaded, s.views, s.tags = true, views, tags
		}
	})
}

func (d *Desktop) saveCurrentAssetViewOnUI() {
	s := &d.assetViews
	name := strings.TrimSpace(s.name)
	if !s.loaded || s.busy || name == "" {
		return
	}
	index := slices.IndexFunc(s.views, func(view assetSavedView) bool { return view.ID == s.selected })
	for i, view := range s.views {
		if i != index && strings.EqualFold(view.Name, name) {
			s.feedback = "A saved view with that name already exists."
			return
		}
	}
	id := uuid.NewString()
	if index >= 0 {
		id = s.views[index].ID
	}
	var tagName string
	catalog, tagKey := d.currentAssetTagCatalog(), d.currentAssetTagKey()
	if tagKey > 0 && tagKey <= len(catalog.options) {
		tagName = catalog.options[tagKey-1].name
	}
	fit := "cover"
	if d.galleryOptions.contain {
		fit = "contain"
	}
	size := d.galleryOptions.size
	layout := "list"
	if d.assetGallery {
		layout = "gallery"
	}
	view := assetSavedView{
		ID: id, Name: name, Search: d.assetSearch,
		Status: savedAssetStatusIDs[d.assetStatus], Pairing: savedAssetPairingIDs[d.pairingFilter],
		Sort: savedAssetSortIDs[d.assetSort], Layout: layout, Size: &size, Fit: &fit,
		OnlyMissing: d.availabilityFilter == availabilityMissingActive,
	}
	if view.OnlyMissing && view.Status == "all" {
		view.Status, view.OnlyMissing = "missing", false
	}
	d.writeAssetSavedViewsOnUI(slices.Clone(s.views), index, view, tagName, false)
}

func (d *Desktop) deleteAssetSavedViewOnUI() {
	s := &d.assetViews
	index := slices.IndexFunc(s.views, func(view assetSavedView) bool { return view.ID == s.selected })
	if s.loaded && !s.busy && index >= 0 {
		d.writeAssetSavedViewsOnUI(slices.Clone(s.views), index, assetSavedView{}, "", true)
	}
}

func (d *Desktop) writeAssetSavedViewsOnUI(views []assetSavedView, index int, view assetSavedView, tagName string, remove bool) {
	set := d.settingsSet
	if set == nil {
		set = (&service.SettingsService{}).Set
	}
	d.startAssetSavedViewsWorkOnUI(func(path string) func(*assetSavedViewsState) {
		var err error
		var tags []service.TagInfo
		if tagName != "" {
			tags, err = (&service.TagService{}).ListTags(path)
			if err == nil {
				i := slices.IndexFunc(tags, func(tag service.TagInfo) bool { return tag.Name == tagName })
				if i < 0 {
					err = errors.New("the filter tag no longer exists")
				} else {
					view.TagID = tags[i].ID
				}
			}
		}
		if remove {
			views = slices.Delete(views, index, index+1)
		} else if index >= 0 {
			views[index] = view
		} else {
			views = append(views, view)
		}
		if err == nil {
			var raw []byte
			raw, err = json.Marshal(views)
			if err == nil {
				err = set(path, savedAssetViewsKey, string(raw))
			}
		}
		if err != nil {
			slog.Warn("write_asset_saved_views", "error", err)
		}
		return func(s *assetSavedViewsState) {
			if err != nil {
				s.feedback = "The change to saved views could not be saved."
				return
			}
			if tags != nil {
				s.tags = tags
			}
			s.views, s.selected, s.name = views, view.ID, view.Name
			if remove {
				d.applyAssetSavedViewOnUI(defaultAssetSavedViews[0])
			}
			s.feedback = "Saved views updated."
		}
	})
}

func (d *Desktop) applyAssetSavedViewOnUI(view assetSavedView) {
	status := assetStatusMode(slices.Index(savedAssetStatusIDs, view.Status))
	if view.Status == "missing" {
		status = assetStatusAll
	}
	var tagKey int
	if view.TagID != 0 {
		tags := d.assetViews.tags
		i := slices.IndexFunc(tags, func(tag service.TagInfo) bool { return tag.ID == view.TagID })
		if status == assetStatusAll {
			d.workspace.prepareAllAssetsOnUI()
		}
		if i >= 0 {
			catalog := d.currentAssetTagCatalog()
			if status != d.assetStatus {
				catalog = buildAssetTagFilterCatalog(d.workspace.assetSnapshot(status))
			}
			for _, option := range catalog.options {
				if option.name == tags[i].Name {
					tagKey = option.key
					break
				}
			}
		}
		if tagKey == 0 {
			d.assetViews.feedback = "The tag for this saved view is not available."
			return
		}
	}
	d.showAllAssetsOnUI()
	d.setAssetStatusOnUI(status)
	d.pairingFilter = assetPairingFilter(slices.Index(savedAssetPairingIDs, view.Pairing))
	d.availabilityFilter = availabilityAllActive
	if view.OnlyMissing || view.Status == "missing" {
		d.availabilityFilter = availabilityMissingActive
	}
	d.assetTagFilterKey = tagKey
	if status == assetStatusActive {
		d.tagFilterKey = tagKey
	}
	d.assetSort = assetSortOrder(slices.Index(savedAssetSortIDs, view.Sort))
	d.assetGallery = view.Layout == "gallery"
	if view.Size != nil {
		d.galleryOptions.size = *view.Size
	}
	if view.Fit != nil {
		d.galleryOptions.contain = *view.Fit == "contain"
	}
	d.setAssetSearchOnUI(view.Search)
	d.rebuildAssetOrder()
	d.selectAssetOnUI(0)
	d.bumpPaletteContextOnUI()
	d.assetViews.selected, d.assetViews.name, d.assetViews.feedback = view.ID, view.Name, ""
	if slices.ContainsFunc(defaultAssetSavedViews, func(item assetSavedView) bool { return item.ID == view.ID }) {
		d.assetViews.name = ""
	}
}
