package nativeui

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

type nativeArrangeFixtureOptions struct {
	additionalNodes []chronolayout.Node
	additionalEdges []chronolayout.Edge
	orphanIDs       []string
	unplacedIDs     map[string]bool
	nullSizeIDs     map[string]bool
	layoutWidth     string
	groupSpacing    string
}

type nativeArrangeFixture struct {
	path    string
	input   chronolayout.Input
	ids     map[string]int64
	orphans map[string]service.GeometryUpdate
}

func readNativeArrangeGolden(t *testing.T, name string) chronolayout.Input {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("chronolayout", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Input chronolayout.Input `json:"input"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	fixture.Input.Previous = nil
	return fixture.Input
}

func seedNativeArrangeFixture(
	t *testing.T,
	name string,
	input chronolayout.Input,
	options nativeArrangeFixtureOptions,
) nativeArrangeFixture {
	t.Helper()
	isolateConfigDir(t)
	input.Previous = nil
	input.Nodes = append(input.Nodes, options.additionalNodes...)
	input.Edges = append(input.Edges, options.additionalEdges...)
	path := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	nodeByID := make(map[string]chronolayout.Node, len(input.Nodes))
	for _, node := range input.Nodes {
		if _, exists := nodeByID[node.ID]; exists {
			t.Fatalf("duplicate fixture node %q", node.ID)
		}
		nodeByID[node.ID] = node
	}
	imageIDs := make([]string, 0, len(nodeByID)+len(options.orphanIDs))
	for id := range nodeByID {
		imageIDs = append(imageIDs, id)
	}
	for _, id := range options.orphanIDs {
		if _, exists := nodeByID[id]; exists {
			t.Fatalf("orphan %q is also a layout node", id)
		}
		imageIDs = append(imageIDs, id)
	}
	sort.Strings(imageIDs)
	for index, id := range imageIDs {
		writePNG(t, filepath.Join(path, id+".png"), color.RGBA{R: uint8(60 + index*13), G: 120, B: 180, A: 255})
	}

	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	path = repository.Path
	if _, err := repository.ScanAndRegisterImages(t.Context()); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	rows, err := repository.ListImages()
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	ids := make(map[string]int64, len(rows))
	for _, row := range rows {
		ids[filepath.Base(row.FilePath)] = row.ID
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	images := &service.ImageService{}
	updates := make([]service.GeometryUpdate, 0, len(imageIDs))
	orphans := make(map[string]service.GeometryUpdate, len(options.orphanIDs))
	for index, id := range imageIDs {
		node, isLayoutNode := nodeByID[id]
		w, h := node.Width, node.Height
		if !isLayoutNode {
			w, h = canvasDefaultNodeWidth, canvasDefaultNodeHeight
		}
		if options.nullSizeIDs[id] {
			w, h = 0, 0
		}
		// Keep the intentionally unarranged seed visible so UI tests can compare
		// its live card positions with the arranged positions before reopening.
		x := 24 + float64(index%3)*260
		y := 24 + float64(index/3)*180
		var xValue, yValue *float64 = &x, &y
		if options.unplacedIDs[id] {
			xValue, yValue = nil, nil
		}
		var wValue, hValue *float64
		if w > 0 && h > 0 {
			wValue, hValue = &w, &h
		}
		update := service.GeometryUpdate{ImageID: ids[id+".png"], X: xValue, Y: yValue, W: wValue, H: hValue}
		updates = append(updates, update)
		if !isLayoutNode {
			orphans[id] = update
		}
	}
	if len(updates) > 0 {
		if err := images.SetGeometry(path, updates); err != nil {
			t.Fatal(err)
		}
	}
	edges := append([]chronolayout.Edge(nil), input.Edges...)
	sort.SliceStable(edges, func(i, j int) bool { return edges[i].PairingOrder < edges[j].PairingOrder })
	for _, edge := range edges {
		if err := images.LinkSource(path, ids[edge.Source+".png"], ids[edge.Target+".png"]); err != nil {
			t.Fatal(err)
		}
	}
	settings := &service.SettingsService{}
	if options.layoutWidth != "" {
		if err := settings.Set(path, arrangeLayoutWidthSetting, options.layoutWidth); err != nil {
			t.Fatal(err)
		}
	}
	if options.groupSpacing != "" {
		if err := settings.Set(path, arrangeGroupSpacingSetting, options.groupSpacing); err != nil {
			t.Fatal(err)
		}
	}
	if len(input.Nodes) == 0 && len(input.Edges) > 0 {
		t.Fatal("fixture has edges without nodes")
	}
	return nativeArrangeFixture{path: path, input: input, ids: ids, orphans: orphans}
}

func countNativeArrangeHistory(t *testing.T, path string) int {
	t.Helper()
	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repository.Close()
	var count int
	if err := repository.DB.QueryRow(`SELECT COUNT(*) FROM operation_log`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func nativeGeometrySnapshot(t *testing.T, path string) *service.LayoutSnapshot {
	t.Helper()
	snapshot, err := (&service.ImageService{}).GetLayoutSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func nativeImageByID(t *testing.T, snapshot *service.LayoutSnapshot, id int64) service.LayoutImage {
	t.Helper()
	for _, image := range snapshot.Images {
		if image.ID == id {
			return image
		}
	}
	t.Fatalf("layout snapshot has no image %d", id)
	return service.LayoutImage{}
}

func requireNativeArrangeSettings(t *testing.T, result *desktopArrangePayload, width, spacing float64) {
	t.Helper()
	if result == nil || result.LayoutWidth != width || result.GroupSpacing != spacing {
		t.Fatalf("arrange used settings %#v, want width %.0f and spacing %.0f", result, width, spacing)
	}
}
