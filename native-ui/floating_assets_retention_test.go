package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestFloatingAssetsRetainsRowsWhileFiltering(t *testing.T) {
	isolateConfigDir(t)
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	for _, size := range [][2]float32{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			path := t.TempDir()
			for i := range 26 {
				name := fmt.Sprintf("commonskip%02d.png", i)
				if i < 10 {
					name = fmt.Sprintf("commonkeep%02d.png", i)
				}
				writePNG(t, filepath.Join(path, name), color.RGBA{R: uint8(40 + i*6), G: 130, B: 220, A: 255})
			}
			repo, err := store.Bootstrap(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
				repo.Close()
				t.Fatal(err)
			}
			catalog, err := repo.ListImages()
			repo.Close()
			if err != nil {
				t.Fatal(err)
			}
			cached := cachedPreviewFixtureSupported()
			if cached {
				for _, row := range catalog {
					seedPreviewCache(t, path, row, canvasPosterTier)
				}
			}
			d, q, v := openPreviewWindowMedia(t, path)
			var requests atomic.Int64
			if cached {
				d.preview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, req service.PreviewRequest) (service.PreviewResult, error) {
					requests.Add(1)
					return session.Lookup(ctx, req)
				}
			}
			v.Resize(size[0], size[1])
			v.Frame()
			click := func(label string) {
				t.Helper()
				if err := v.Click(label); err != nil {
					t.Fatal(err)
				}
				v.Frame()
			}
			click("Assets")
			click("Asset list view")
			var label string
			for _, asset := range d.workspace.Assets {
				if asset.FileName == "commonkeep05.png" {
					label = assetListItemLabel(asset.ID, asset.FileName)
					break
				}
			}
			nodeID := func(label string) uint64 {
				for _, node := range v.Access().Nodes {
					if node.Label == label {
						return node.ID
					}
				}
				return 0
			}
			list, ok := v.AccessNamed("Asset list")
			if !ok {
				t.Fatal("asset list absent")
			}
			initial, _ := v.AccessNamed(label)
			v.Scroll(ui.Point{X: list.Bounds.X + 30, Y: list.Bounds.Y + 100}, 0, max(0, initial.Bounds.Y-list.Bounds.Y-124))
			v.Frame()
			item, _ := v.AccessNamed(label)
			beforeID := nodeID(label)
			if beforeID == 0 || item.Bounds.H == 0 {
				t.Fatalf("fixture row not visible after scroll: %+v", item)
			}
			click(label)
			beforeSelection := slices.Clone(d.canvasDrawers.assetsSelection)
			click("Search Assets")
			demand := slices.Clone(d.canvasPosterDemand.drawerKeys)
			if cached {
				awaitCanvasPosters(t, d, q, v, len(demand), len(demand))
			}
			beforeRequests := requests.Load()
			start := len(v.Remakes())
			var observed []string
			for _, part := range []string{"c", "o", "m", "m", "o", "n", " keep"} {
				v.Type(part)
				v.Frame()
				current, _ := v.AccessNamed(label)
				observed = append(observed, fmt.Sprintf("%s:id=%d y=%.0f membership=%d", d.assetSearch, nodeID(label), current.Bounds.Y, len(d.currentVisibleAssetIDsOnUI())))
				if part != " keep" && (nodeID(label) != beforeID || current.Bounds != item.Bounds ||
					!slices.Equal(d.canvasPosterDemand.drawerKeys, demand) || requests.Load() != beforeRequests) {
					t.Errorf("same membership after %q changed row, scroll or warm poster demand", d.assetSearch)
				}
				if !v.Focused("Search Assets") {
					t.Fatal("typing lost focus")
				}
			}
			var remakes []string
			for _, remake := range v.Remakes()[start:] {
				if strings.Contains(remake.At, "desktop_drawer_assets.go") && remake.Made > 100 {
					remakes = append(remakes, fmt.Sprintf("%s made=%d retired=%d", remake.At, remake.Made, remake.Retired))
				}
			}
			t.Logf("retained origin id=%d y=%.0f, typing=%v, heavy remakes=%v", beforeID, item.Bounds.Y, observed, remakes)
			t.Logf("startup and Assets diagnostics: %v", v.Untracked())
			if len(remakes) != 0 || nodeID(label) != beforeID {
				t.Errorf("results subtree remounted (surviving row id %d → %d)", beforeID, nodeID(label))
			}
			if len(d.currentVisibleAssetIDsOnUI()) != 10 || !slices.Equal(d.canvasDrawers.assetsSelection, beforeSelection) {
				t.Fatalf("actual filter removal did not update results")
			}
			click("Asset gallery view")
			if !v.Focused("Asset gallery view") || !d.assetGallery {
				t.Fatal("grid switch lost focus or did not apply")
			}
			grid := nodeID("Asset gallery")
			click("Search Assets")
			v.Key(ui.Cmd, ui.KeyA)
			v.Type("common")
			v.Frame()
			if grid == 0 || grid != nodeID("Asset gallery") || len(d.currentVisibleAssetIDsOnUI()) != 26 {
				t.Fatal("grid container did not survive membership expansion")
			}
			for range 4 {
				for _, query := range []string{"zzzz", "common"} {
					v.Key(ui.Cmd, ui.KeyA)
					v.Type(query)
					v.Frame()
					empty := query == "zzzz"
					if nodeID("Asset gallery") != grid || !v.Focused("Search Assets") || (len(d.currentVisibleAssetIDsOnUI()) == 0) != empty ||
						v.HasText("No "+assetStatusActive.noun()+" match this search.") != empty {
						t.Fatalf("search %q: focus, results, or empty feedback incorrect: %v", query, v.Texts())
					}
				}
			}
			if nodeID("Asset gallery") != grid {
				t.Error("grid remounted crossing empty boundary")
			}
			v.MoveTo(ui.Point{X: 100, Y: 210})
			v.Resize(size[0]+40, size[1]+20)
			v.Frame()
			if nodeID("Asset gallery") != grid || !v.Focused("Search Assets") {
				t.Fatal("hover or resize remounted the grid or moved focus")
			}
			click("Asset list view")
			if !v.Focused("Asset list view") || d.assetGallery {
				t.Fatal("list switch lost focus or did not apply")
			}
			v.Key(ui.Cmd, ui.KeyComma)
			v.Frame()
			click("Appearance")
			clickSettingsSelector(t, v, "Theme")
			for _, at := range v.Untracked() {
				for _, filename := range []string{"desktop_canvas_view.go", "desktop.go", "workspace_canvas_shell.go", "settings_view.go", "desktop_settings.go"} {
					if strings.Contains(filepath.ToSlash(at), "/"+filename+":") {
						t.Errorf("unexpected unbound read at %s", at)
					}
				}
			}
		})
	}
}
