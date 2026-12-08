package nativeui

import (
	"slices"
	"strings"
)

type paletteEmittedOption struct {
	ID      string
	Enabled bool
}

type paletteEmissionContext struct {
	Query                   string
	QueryTooLong            bool
	AssetMode               bool
	ShortcutsOnly           bool
	OwnerGeneration         uint64
	OwnerGenerationRequired bool
	AssetRepositoryID       string
	AssetRequestID          string
	DataRepositoryID        string
	DataRequestID           string
	AssetQuery              string
	AssetQueryTooLong       bool
	IdentityValid           bool
	Ready                   bool
}

type paletteEmission struct {
	Context      paletteEmissionContext
	Options      []paletteEmittedOption
	PopupEmitted bool
}

type paletteActivationInput struct {
	Previous          paletteEmission
	Current           paletteEmission
	LiveContext       paletteEmissionContext
	Open              bool
	Focused           bool
	Composing         bool
	ChosenID          string
	HasChosen         bool
	Submitted         bool
	OptionHighlighted bool
}

type paletteActivation struct {
	ID       string
	Asset    bool
	Activate bool
}

func paletteActivationContext(state *CommandPaletteState, data CommandPaletteData, query string, queryTooLong bool, snapshot paletteSnapshot) paletteEmissionContext {
	assetQuery, assetQueryTooLong := "", false
	assetRepositoryID, assetRequestID, dataRepositoryID, dataRequestID := "", "", "", ""
	identityValid := true
	if snapshot.assetMode {
		assetQuery, assetQueryTooLong = boundedPaletteInput(data.AssetQuery)
		assetRepositoryID, identityValid = boundedPaletteIdentity(state.AssetRepositoryID)
		var valid bool
		assetRequestID, valid = boundedPaletteIdentity(state.AssetRequestID)
		identityValid = identityValid && valid
		dataRepositoryID, valid = boundedPaletteIdentity(data.AssetRepositoryID)
		identityValid = identityValid && valid
		dataRequestID, valid = boundedPaletteIdentity(data.AssetRequestID)
		identityValid = identityValid && valid
	}
	ownerGeneration := data.OwnerGeneration
	if !data.OwnerGenerationRequired {
		ownerGeneration = 0
	}
	context := paletteEmissionContext{
		Query: query, QueryTooLong: queryTooLong,
		AssetMode: snapshot.assetMode, ShortcutsOnly: data.ShortcutsOnly,
		OwnerGeneration: ownerGeneration, OwnerGenerationRequired: data.OwnerGenerationRequired,
		AssetRepositoryID: assetRepositoryID, AssetRequestID: assetRequestID,
		DataRepositoryID: dataRepositoryID, DataRequestID: dataRequestID,
		AssetQuery: assetQuery, AssetQueryTooLong: assetQueryTooLong,
		IdentityValid: identityValid,
		Ready: !queryTooLong && (!data.OwnerGenerationRequired || data.OwnerGeneration != 0) && snapshot.commandError == "" &&
			(!snapshot.assetMode || snapshot.assetState == paletteAssetsReady && identityValid),
	}
	return context
}

func boundedPaletteIdentity(value string) (string, bool) {
	if value == "" || !paletteFieldWithinLimit(value) {
		return "", false
	}
	return strings.Clone(value), true
}

func decidePaletteActivation(input paletteActivationInput) paletteActivation {
	context := input.Current.Context
	if !input.Open || !input.Focused || input.Composing || !input.Current.PopupEmitted ||
		!input.Previous.PopupEmitted || context != input.Previous.Context ||
		context != input.LiveContext ||
		!context.Ready || context.OwnerGenerationRequired && context.OwnerGeneration == 0 ||
		context.QueryTooLong || !context.IdentityValid ||
		context.AssetMode && (context.AssetQueryTooLong || context.AssetRepositoryID == "" ||
			context.AssetRequestID == "" || context.AssetRepositoryID != context.DataRepositoryID ||
			context.AssetRequestID != context.DataRequestID || context.AssetQuery != paletteQuery(context.Query)) {
		return paletteActivation{}
	}
	if !paletteEmissionsAgree(input.Previous, input.Current) {
		return paletteActivation{}
	}

	if input.HasChosen {
		option, found := findPaletteOption(input.Current.Options, input.ChosenID)
		if !found || !option.Enabled {
			return paletteActivation{}
		}
		if strings.HasPrefix(input.ChosenID, "command:") && !context.AssetMode {
			id := strings.TrimPrefix(input.ChosenID, "command:")
			if id != "" {
				return paletteActivation{ID: id, Activate: true}
			}
		}
		if strings.HasPrefix(input.ChosenID, "asset:") && context.AssetMode {
			id := strings.TrimPrefix(input.ChosenID, "asset:")
			if id != "" {
				return paletteActivation{ID: id, Asset: true, Activate: true}
			}
		}
		return paletteActivation{}
	}
	if !input.Submitted || input.OptionHighlighted || len(input.Current.Options) == 0 {
		return paletteActivation{}
	}
	first := input.Current.Options[0]
	if !first.Enabled {
		return paletteActivation{}
	}
	if context.AssetMode {
		if strings.HasPrefix(first.ID, "asset:") {
			return paletteActivation{ID: strings.TrimPrefix(first.ID, "asset:"), Asset: true, Activate: true}
		}
		return paletteActivation{}
	}
	if context.ShortcutsOnly || !strings.HasPrefix(first.ID, "command:") {
		return paletteActivation{}
	}
	return paletteActivation{ID: strings.TrimPrefix(first.ID, "command:"), Activate: true}
}

func paletteEmissionsAgree(previous, current paletteEmission) bool {
	return previous.PopupEmitted && current.PopupEmitted && previous.Context == current.Context &&
		slices.Equal(previous.Options, current.Options) && uniquePaletteOptions(current.Options)
}

func uniquePaletteOptions(options []paletteEmittedOption) bool {
	seen := make(map[string]struct{}, len(options))
	for _, option := range options {
		if option.ID == "" {
			return false
		}
		if _, exists := seen[option.ID]; exists {
			return false
		}
		seen[option.ID] = struct{}{}
	}
	return true
}

func findPaletteOption(options []paletteEmittedOption, id string) (paletteEmittedOption, bool) {
	var found paletteEmittedOption
	count := 0
	for _, option := range options {
		if option.ID == id {
			found = option
			count++
		}
	}
	return found, count == 1
}
