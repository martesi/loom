package nativeui

import (
	"slices"
)

type paletteAssetNavigation struct {
	query                   string
	repositoryID            string
	requestID               string
	ownerGeneration         uint64
	ownerGenerationRequired bool
	assetIDs                []string
	activeIndex             int
	lastRenderedIndex       int
	hasRenderedIndex        bool
	pendingEnter            bool
}

func syncPaletteAssetNavigation(state *CommandPaletteState, data CommandPaletteData, snapshot paletteSnapshot) {
	if !snapshot.assetMode || snapshot.assetState != paletteAssetsReady {
		state.assetNavigation = paletteAssetNavigation{}
		return
	}

	assetIDs := make([]string, len(snapshot.assets))
	for index, asset := range snapshot.assets {
		assetIDs[index] = asset.id
	}
	navigation := &state.assetNavigation
	if navigation.query != snapshot.query || navigation.repositoryID != data.AssetRepositoryID ||
		navigation.requestID != data.AssetRequestID || navigation.ownerGeneration != data.OwnerGeneration ||
		navigation.ownerGenerationRequired != data.OwnerGenerationRequired || !slices.Equal(navigation.assetIDs, assetIDs) {
		*navigation = paletteAssetNavigation{
			query: snapshot.query, repositoryID: data.AssetRepositoryID,
			requestID: data.AssetRequestID, ownerGeneration: data.OwnerGeneration,
			ownerGenerationRequired: data.OwnerGenerationRequired,
			assetIDs:                slices.Clone(assetIDs),
		}
		return
	}
	if len(assetIDs) == 0 {
		navigation.activeIndex = 0
		return
	}
	boundedIndex := min(navigation.activeIndex, len(assetIDs)-1)
	navigation.activeIndex = boundedIndex
}

func movePaletteAssetNavigation(state *CommandPaletteState, count, delta int) bool {
	if count == 0 {
		return false
	}
	navigation := &state.assetNavigation
	next := max(0, min(count-1, navigation.activeIndex+delta))
	if next == navigation.activeIndex {
		return false
	}
	navigation.activeIndex = next
	return true
}

// MyGo's combobox starts at -1. The command palette starts at the first row
// and moves from it on the first arrow key, like the repository asset picker.
type paletteCommandNavigation struct {
	index, renderedIndex               int
	rendered, pendingEnter, interacted bool
}
