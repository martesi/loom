package nativeui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const savedAssetViewsKey = "assets.saved_views"

var savedAssetStatusIDs = []string{"active", "archived", "trashed", "all"}
var savedAssetSortIDs = []string{"recent", "oldest", "name-asc", "name-desc"}
var savedAssetPairingIDs = []string{"", "paired", "unpaired"}

// Field names and the repository settings key are shared with Wails.
type assetSavedView struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Search      string  `json:"search"`
	Status      string  `json:"status"`
	Pairing     string  `json:"pairing"`
	TagID       int64   `json:"tagId"`
	Sort        string  `json:"sort"`
	Layout      string  `json:"layout"`
	Size        *int    `json:"gallerySize,omitempty"`
	Fit         *string `json:"galleryFit,omitempty"`
	OnlyMissing bool    `json:"onlyMissing,omitempty"`
}

var defaultAssetSavedViews = []assetSavedView{
	{ID: "default-recent", Name: "Recent", Status: "active", Sort: "recent", Layout: "list"},
	{ID: "default-unpaired", Name: "Unpaired", Status: "active", Pairing: "unpaired", Sort: "recent", Layout: "gallery"},
}

func parseSavedAssetViews(value string) ([]assetSavedView, error) {
	if value == "" {
		return nil, nil
	}
	var records []json.RawMessage
	if err := json.Unmarshal([]byte(value), &records); err != nil {
		return nil, fmt.Errorf("parse saved asset views: %w", err)
	}
	if records == nil {
		return nil, fmt.Errorf("saved asset views must be an array")
	}
	views := make([]assetSavedView, 0, len(records))
	seen := map[string]bool{"default-recent": true, "default-unpaired": true}
	for index, record := range records {
		var view assetSavedView
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(record, &view); err != nil {
			return nil, fmt.Errorf("parse saved asset view %d: %w", index+1, err)
		}
		if err := json.Unmarshal(record, &fields); err != nil {
			return nil, fmt.Errorf("parse saved asset view fields %d: %w", index+1, err)
		}
		// An older Wails record used a Canvas placement filter. Pairing is
		// unrelated to placement; apply no pairing filter for that record.
		_, hasLegacyPlacement := fields["placement"]
		for _, key := range []string{"id", "name", "search", "status", "pairing", "tagId", "sort", "layout"} {
			if key == "pairing" && hasLegacyPlacement && fields[key] == nil {
				continue
			}
			if raw := fields[key]; raw == nil || string(raw) == "null" {
				return nil, fmt.Errorf("saved asset view %d is missing %s", index+1, key)
			}
		}
		if view.ID == "" || seen[view.ID] || strings.TrimSpace(view.Name) == "" ||
			(!slices.Contains(savedAssetStatusIDs, view.Status) && view.Status != "missing") ||
			!slices.Contains(savedAssetPairingIDs, view.Pairing) || !slices.Contains(savedAssetSortIDs, view.Sort) ||
			(view.Layout != "list" && view.Layout != "gallery") || view.TagID < 0 ||
			(view.Size != nil && (*view.Size < -1 || *view.Size > 1)) ||
			(view.Fit != nil && *view.Fit != "cover" && *view.Fit != "contain") {
			return nil, fmt.Errorf("saved asset view %d has invalid fields", index+1)
		}
		seen[view.ID] = true
		views = append(views, view)
	}
	return views, nil
}
