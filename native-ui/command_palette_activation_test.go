package nativeui

import "testing"

func testPaletteEmission(query string, options ...paletteEmittedOption) paletteEmission {
	return paletteEmission{
		Context: paletteEmissionContext{Query: query, OwnerGeneration: 7, OwnerGenerationRequired: true, Ready: true, IdentityValid: true},
		Options: options, PopupEmitted: true,
	}
}

func TestDecidePaletteActivationUsesOneBoundedTransaction(t *testing.T) {
	command := paletteEmittedOption{ID: "command:open-canvas", Enabled: true}
	base := paletteActivationInput{
		Previous:    testPaletteEmission("", command),
		Current:     testPaletteEmission("", command),
		LiveContext: testPaletteEmission("", command).Context,
		Open:        true, Focused: true,
	}
	tests := []struct {
		name   string
		change func(*paletteActivationInput)
		wantID string
	}{
		{name: "chosen item", change: func(input *paletteActivationInput) { input.HasChosen, input.ChosenID = true, command.ID }, wantID: "open-canvas"},
		{name: "first result fallback", change: func(input *paletteActivationInput) { input.Submitted = true }, wantID: "open-canvas"},
		{name: "same-build query change", change: func(input *paletteActivationInput) {
			input.HasChosen, input.ChosenID, input.Submitted = true, command.ID, true
			input.LiveContext.Query = "open"
		}},
		{name: "same-build query change blocks fallback", change: func(input *paletteActivationInput) {
			input.Submitted = true
			input.LiveContext.Query = "open"
		}},
		{name: "owner generation changed", change: func(input *paletteActivationInput) {
			input.HasChosen, input.ChosenID = true, command.ID
			input.Current.Context.OwnerGeneration++
			input.LiveContext.OwnerGeneration++
		}},
		{name: "reordered options", change: func(input *paletteActivationInput) {
			input.HasChosen, input.ChosenID = true, command.ID
			input.Current.Options = append(input.Current.Options, paletteEmittedOption{ID: "command:other", Enabled: true})
		}},
		{name: "enabled state changed", change: func(input *paletteActivationInput) {
			input.HasChosen, input.ChosenID = true, command.ID
			input.Current.Options[0].Enabled = false
		}},
		{name: "duplicate IDs", change: func(input *paletteActivationInput) {
			input.HasChosen, input.ChosenID = true, command.ID
			input.Current.Options = append(input.Current.Options, command)
			input.Previous.Options = append(input.Previous.Options, command)
		}},
		{name: "popup not emitted", change: func(input *paletteActivationInput) {
			input.HasChosen, input.ChosenID = true, command.ID
			input.Current.PopupEmitted = false
		}},
		{name: "closed", change: func(input *paletteActivationInput) { input.Submitted, input.Open = true, false }},
		{name: "unfocused", change: func(input *paletteActivationInput) { input.Submitted, input.Focused = true, false }},
		{name: "composing", change: func(input *paletteActivationInput) { input.Submitted, input.Composing = true, true }},
		{name: "highlight blocks fallback", change: func(input *paletteActivationInput) { input.Submitted, input.OptionHighlighted = true, true }},
		{name: "shortcut groups have no fallback", change: func(input *paletteActivationInput) {
			input.Submitted = true
			input.Current.Context.ShortcutsOnly = true
			input.Previous.Context.ShortcutsOnly = true
			input.LiveContext.ShortcutsOnly = true
		}},
		{name: "owner missing", change: func(input *paletteActivationInput) {
			input.Submitted = true
			input.Current.Context.OwnerGeneration = 0
			input.Previous.Context.OwnerGeneration = 0
			input.LiveContext.OwnerGeneration = 0
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := base
			input.Previous = paletteEmission{Context: base.Previous.Context, Options: append([]paletteEmittedOption(nil), base.Previous.Options...), PopupEmitted: true}
			input.Current = paletteEmission{Context: base.Current.Context, Options: append([]paletteEmittedOption(nil), base.Current.Options...), PopupEmitted: true}
			test.change(&input)
			got := decidePaletteActivation(input)
			if (got.Activate && got.ID != test.wantID) || (!got.Activate && test.wantID != "") {
				t.Fatalf("activation = %#v, want ID %q", got, test.wantID)
			}
		})
	}
}

func TestDecidePaletteActivationValidatesAssetIdentityAndDisabledChoice(t *testing.T) {
	asset := paletteEmittedOption{ID: "asset:portrait", Enabled: true}
	base := testPaletteEmission("@portrait", asset)
	base.Context.AssetMode = true
	base.Context.AssetQuery = "portrait"
	base.Context.AssetRepositoryID = "repo-a"
	base.Context.AssetRequestID = "request-a"
	base.Context.DataRepositoryID = "repo-a"
	base.Context.DataRequestID = "request-a"
	input := paletteActivationInput{
		Previous: base, Current: base, LiveContext: base.Context,
		Open: true, Focused: true,
		HasChosen: true, ChosenID: asset.ID,
	}
	if got := decidePaletteActivation(input); !got.Activate || !got.Asset || got.ID != "portrait" {
		t.Fatalf("ready asset activation = %#v", got)
	}
	input.ChosenID = "command:portrait"
	if got := decidePaletteActivation(input); got.Activate {
		t.Fatalf("command identity activated in asset mode: %#v", got)
	}
	input.ChosenID = asset.ID
	input.Current.Context.AssetRequestID = "request-b"
	input.LiveContext.AssetRequestID = "request-b"
	if got := decidePaletteActivation(input); got.Activate {
		t.Fatalf("changed request identity activated asset: %#v", got)
	}
	input = paletteActivationInput{
		Previous:    testPaletteEmission("", paletteEmittedOption{ID: "command:disabled", Enabled: false}),
		Current:     testPaletteEmission("", paletteEmittedOption{ID: "command:disabled", Enabled: false}),
		LiveContext: testPaletteEmission("", paletteEmittedOption{ID: "command:disabled", Enabled: false}).Context,
		Open:        true, Focused: true,
		HasChosen: true, ChosenID: "command:disabled", Submitted: true,
	}
	if got := decidePaletteActivation(input); got.Activate {
		t.Fatalf("disabled chosen result activated or fell back: %#v", got)
	}
	command := testPaletteEmission("", paletteEmittedOption{ID: "asset:portrait", Enabled: true})
	input = paletteActivationInput{
		Previous: command, Current: command, LiveContext: command.Context,
		Open: true, Focused: true, HasChosen: true, ChosenID: "asset:portrait",
	}
	if got := decidePaletteActivation(input); got.Activate {
		t.Fatalf("asset identity activated in command mode: %#v", got)
	}
}
