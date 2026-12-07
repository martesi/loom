package nativeui

import "slices"

type paletteAssetNavigation struct {
	query                   string
	repositoryID            string
	requestID               string
	ownerGeneration         uint64
	ownerGenerationRequired bool
	assetIDs                []string
	activeIndex             int
}

func syncPaletteAssetNavigation(state *CommandPaletteState, data CommandPaletteData, snapshot paletteSnapshot) bool {
	if !snapshot.assetMode || !snapshot.activeAssetsOnly {
		state.assetNavigation = paletteAssetNavigation{}
		return false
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
		return true
	}
	if len(assetIDs) == 0 {
		if navigation.activeIndex != 0 {
			navigation.activeIndex = 0
			return true
		}
		return false
	}
	boundedIndex := min(navigation.activeIndex, len(assetIDs)-1)
	if boundedIndex != navigation.activeIndex {
		navigation.activeIndex = boundedIndex
		return true
	}
	return false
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
