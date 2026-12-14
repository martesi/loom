package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLandingMarkEmbeddingTracksPackageSVG(t *testing.T) {
	packageMark, err := os.ReadFile(filepath.Join("..", "build", "appicon.icon", "Assets", "loom-mark.svg"))
	if err != nil {
		t.Fatalf("read Wails Loom mark: %v", err)
	}
	if !bytes.Equal(landingMarkSVG, packageMark) {
		t.Fatal("embedded native Loom mark drifted from build/appicon.icon/Assets/loom-mark.svg")
	}
	if unsupported := landingMark.Unsupported(); len(unsupported) != 0 {
		t.Fatalf("MyGo cannot parse Wails Loom SVG features: %v", unsupported)
	}
}

func assertLandingMarkIsDecorative(t *testing.T, tester *ui.Tester) {
	t.Helper()
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleImage {
			t.Fatalf("decorative Loom mark unexpectedly appears in accessibility tree: %#v", node)
		}
	}
}

func assertLandingButtonFocusable(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	button, found := tester.AccessByRole(ui.RoleButton, label)
	if !found || !button.Focusable || button.Bounds.W <= 0 || button.Bounds.H <= 0 {
		t.Fatalf("landing button %q accessibility target = %#v, found=%v", label, button, found)
	}
}

func landingMarkViewports() []struct {
	name          string
	width, height int
} {
	return []struct {
		name          string
		width, height int
	}{
		{name: "normal", width: 1200, height: 800},
		{name: "narrow", width: 360, height: 640},
	}
}

func themeName(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

func pixelRound(value float32) int { return int(value + 0.5) }
