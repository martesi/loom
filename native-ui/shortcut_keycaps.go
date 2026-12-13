package nativeui

import (
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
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

func shortcutKeycaps(shortcut string) {
	shortcutKeycapsWithBackground(shortcut, s.Palette.SurfaceHover)
}

func shortcutKeycapsWithBackground(shortcut string, background s.Color) {
	ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		for index, keys := range shortcutKeyLabels(shortcut, runtime.GOOS == "darwin") {
			if index > 0 {
				ui.Text("/").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
			for _, key := range keys {
				ui.Text(key).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MinWidth(20), s.Height(20), s.Padding(0, 4), s.TextAlign(s.Center), s.Radius(4), s.Background(background))
			}
		}
	})
}
