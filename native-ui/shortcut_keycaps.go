package nativeui

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
)

func shortcutKeyLabels(shortcut string, mac bool) [][]string {
	var alternatives [][]string
	for _, chord := range strings.Split(shortcut, " / ") {
		var keys []string
		for _, part := range strings.Split(chord, "+") {
			switch strings.ToLower(strings.TrimSpace(part)) {
			case "mod":
				if mac {
					part = "⌘"
				} else {
					part = "Ctrl"
				}
			case "shift":
				if mac {
					part = "⇧"
				} else {
					part = "Shift"
				}
			case "alt":
				if mac {
					part = "⌥"
				} else {
					part = "Alt"
				}
			case "arrowup":
				part = "↑"
			case "arrowdown":
				part = "↓"
			case "arrowleft":
				part = "←"
			case "arrowright":
				part = "→"
			case "backspace":
				part = "⌫"
			case "delete":
				part = "Del"
			case "enter":
				part = "↵"
			case "escape":
				part = "Esc"
			}
			if part != "" {
				keys = append(keys, part)
			}
		}
		if len(keys) != 0 {
			alternatives = append(alternatives, keys)
		}
	}
	return alternatives
}

func displayShortcutText(shortcut string) string {
	mac := runtime.GOOS == "darwin"
	separator := "+"
	if mac {
		separator = ""
	}
	var labels []string
	for _, keys := range shortcutKeyLabels(shortcut, mac) {
		labels = append(labels, strings.Join(keys, separator))
	}
	return strings.Join(labels, " / ")
}

func shortcutKeycaps(c *ui.Context, shortcut string) {
	theme := c.Theme()
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		for index, keys := range shortcutKeyLabels(shortcut, runtime.GOOS == "darwin") {
			if index > 0 {
				ui.Text(c, "/").FontSize(11).TextColor(theme.TextMuted)
			}
			for _, key := range keys {
				ui.Text(c, key).FontSize(12).TextColor(theme.TextMuted).
					MinWidth(20).Height(20).Padding(0, 4).TextAlign(ui.Center).Radius(4).Background(theme.SurfaceHover)
			}
		}
	})
}
