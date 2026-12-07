package nativeui

const paletteCoverageNotice = "Some results or ordering may be incomplete due to palette search limits."
const paletteDetailsNotice = "Some displayed or accessible details were truncated due to palette limits."
const paletteDiagnosticNotice = "Error details were truncated."
const paletteInvalidIdentityNotice = "A candidate with a missing or oversized ID was omitted; results may be incomplete."
const paletteOwnerNotice = "Action owner identity is unavailable; results are read-only."

// CommandAction is the display and eligibility data for one palette command.
// The palette does not discover commands or perform their work.
type CommandAction struct {
	ID             string
	Label          string
	Description    string
	Category       string
	Aliases        []string
	Shortcut       string
	Shortcuts      []string
	Context        string
	Enabled        bool
	DisabledReason string
	Customizable   bool
}

// PaletteAsset is an asset row supplied by the caller for @ searches.
type PaletteAsset struct {
	ID       string
	FileName string
	FilePath string
	Tags     []string
}

// CommandPaletteState is view state owned by the caller.
type CommandPaletteState struct {
	Open              bool
	Query             string
	AssetRepositoryID string
	AssetRequestID    string

	optionsOpened         bool
	inputFocused          bool
	restoreFocus          bool
	rejectedChoiceID      string
	rejectedChoiceContext paletteEmissionContext
	emission              paletteEmission
	assetNavigation       paletteAssetNavigation
	resultViewport        paletteResultViewportState
}

// CommandPaletteData is the command and asset data to show. RecentIDs are
// ordered from most recent to least recent and are promoted only for commands.
// Assets must already be query-matched and ordered by the caller's search
// provider. The UI does not reproduce Wails MiniSearch or its panel/palette
// ordering policy; the host integration must adapt that provider. The owner
// must set non-empty repository and request IDs. Repository IDs must change
// when the active repository changes. Request IDs must be unique for every
// search or refresh request within a repository and must not be reused while old results
// can still arrive. The component rejects missing or mismatched IDs, query,
// and repository, but cannot detect reuse of an opaque ID by its owner.
// Provider integration and ID-generation behavior need host-level tests.
// MyGo has no public initial-highlight setter. Asset browse owns its initial
// index, arrow movement, and active descendant. Plain command Enter activates
// the first result without claiming it is highlighted; grouped shortcut Enter
// fallback remains absent, unlike Wails.
// AssetSearchUnavailable is an explicit opt-out for hosts without a provider.
// Its zero value preserves standalone callers that supply asset data.
type CommandPaletteData struct {
	// Set OwnerGenerationRequired when the host must validate OwnerGeneration.
	// Standalone callers may omit it when action IDs keep stable callback owners.
	// When enabled, OwnerGeneration must be non-zero and change whenever the action owner,
	// session, catalog revision, callback target, or eligibility context changes.
	// In particular, a caller must change it if an action ID now targets a
	// different callback. Do not reuse a generation while old options may remain
	// emitted. When validation is required, a missing generation renders results read-only.
	OwnerGeneration         uint64
	OwnerGenerationRequired bool
	Actions                 []CommandAction
	Assets                  []PaletteAsset
	AssetResultTotal        int
	AssetRepositoryID       string
	AssetQuery              string
	AssetRequestID          string
	RecentIDs               []string
	Error                   string
	AssetsLoading           bool
	AssetsError             string
	Notice                  string
	ShortcutsOnly           bool
	// ActiveAssetsOnly labels a browse list from the already-loaded active
	// workspace snapshot. It does not enable text search or all-status coverage.
	ActiveAssetsOnly       bool
	AssetSearchUnavailable bool
}

// CommandPaletteActions contains side effects selected by the caller.
type CommandPaletteActions struct {
	// CurrentOwnerGeneration returns the live owner revision on the UI thread.
	// It is required when CommandPaletteData.OwnerGenerationRequired is true,
	// and must agree with CommandPaletteData.OwnerGeneration.
	CurrentOwnerGeneration func() uint64
	Run                    func(CommandAction)
	ChooseAsset            func(PaletteAsset)
	Retry                  func()
	RetryAssets            func()
	Dismiss                func()
}
