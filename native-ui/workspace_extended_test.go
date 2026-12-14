//go:build !native_window_smoke

package nativeui

// The parity suite exercises the original, complete workspace, including
// operations intentionally hidden from the current desktop release.
func init() { extendedWorkspace = true }
