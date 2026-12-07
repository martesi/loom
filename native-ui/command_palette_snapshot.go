package nativeui

import "strings"

func preparePaletteSnapshot(state *CommandPaletteState, data CommandPaletteData) paletteSnapshot {
	snapshot := paletteSnapshot{assetState: paletteAssetsLoading}
	boundedQuery, queryTooLong := boundedPaletteInput(state.Query)
	if queryTooLong {
		snapshot.queryTooLong = true
		return snapshot
	}
	snapshot.assetMode = strings.HasPrefix(strings.TrimSpace(boundedQuery), "@")
	snapshot.query = paletteQuery(boundedQuery)
	if !snapshot.assetMode {
		if data.Error != "" {
			snapshot.commandError, snapshot.report.DiagnosticTruncated = boundedPaletteText(data.Error, commandPaletteMaxFieldRunes)
			return snapshot
		}
		snapshot.commands = paletteResultsWithBudget(data.Actions, data.RecentIDs, snapshot.query, data.ShortcutsOnly, &snapshot.report)
		if data.ShortcutsOnly {
			snapshot.commandGroups = groupPaletteResults(snapshot.commands, &snapshot.report)
		}
		snapshot.resultCount = len(snapshot.commands)
		if snapshot.resultCount == 0 {
			snapshot.noMatchText = "No matching commands"
			if snapshot.report.CoverageIncomplete || snapshot.report.InvalidIdentity {
				snapshot.noMatchText = "No matches among inspected candidates; results may be incomplete."
			}
		}
		return snapshot
	}
	snapshot.activeAssetsOnly = data.ActiveAssetsOnly && snapshot.query == ""
	if data.AssetSearchUnavailable || data.ActiveAssetsOnly && snapshot.query != "" {
		snapshot.assetState = paletteAssetsUnavailable
		return snapshot
	}
	_, providerQueryTooLong := boundedPaletteInput(data.AssetQuery)
	if !paletteFieldWithinLimit(state.AssetRepositoryID) ||
		!paletteFieldWithinLimit(data.AssetRepositoryID) || !paletteFieldWithinLimit(state.AssetRequestID) ||
		!paletteFieldWithinLimit(data.AssetRequestID) {
		snapshot.assetState = paletteAssetsInvalidIdentity
		return snapshot
	}
	if providerQueryTooLong {
		snapshot.assetState = paletteAssetsInvalidQuery
		return snapshot
	}
	if state.AssetRepositoryID == "" || data.AssetRepositoryID == "" || state.AssetRequestID == "" || data.AssetRequestID == "" {
		snapshot.assetState = paletteAssetsLoading
		return snapshot
	}
	if state.AssetRepositoryID != data.AssetRepositoryID || state.AssetRequestID != data.AssetRequestID || data.AssetQuery != snapshot.query {
		snapshot.assetState = paletteAssetsStale
		return snapshot
	}
	if data.AssetsLoading {
		snapshot.assetState = paletteAssetsLoading
		return snapshot
	}
	if data.AssetsError != "" {
		snapshot.assetState = paletteAssetsFailed
		snapshot.assetError, snapshot.report.DiagnosticTruncated = boundedPaletteText(data.AssetsError, commandPaletteMaxFieldRunes)
		return snapshot
	}
	snapshot.assetState = paletteAssetsReady
	snapshot.assets = boundedPaletteAssets(data.Assets, &snapshot.report)
	snapshot.resultCount = len(snapshot.assets)
	if snapshot.resultCount == 0 {
		snapshot.noMatchText = "No matching assets"
		if snapshot.activeAssetsOnly {
			snapshot.noMatchText = "No active assets are available under the current filters."
		}
		if snapshot.report.CoverageIncomplete || snapshot.report.InvalidIdentity {
			snapshot.noMatchText = "No matches among inspected candidates; results may be incomplete."
		}
	}
	return snapshot
}
