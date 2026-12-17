package nativeui

// CommandAction is display and eligibility data for a workspace action.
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
