package nativeui

// Keep the legacy folder and command picker flows available to
// regression fixtures without exposing them in this release.
var extendedWorkspace bool

func revealFileLabel() string {
	if extendedWorkspace {
		return "Show in Folders"
	}
	return "Reveal in File Manager"
}
