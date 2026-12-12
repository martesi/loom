package nativeui

import (
	"context"
	"database/sql"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Port legacy-sets.spec.ts through the native Landing, Assets and Canvas.
func TestNativeLandingOpensLegacySetAsIndependentImages(t *testing.T) {
	isolateConfigDir(t)
	names := []string{"group-alpha.png", "group-beta.png", "group-gamma.png"}
	// Discovery uses the resolved repository path as its SQLite key. Seed
	// the same spelling before the upgrade, including on Windows.
	path := mustResolveRepositoryPath(t, t.TempDir())
	dbPath := seedPreRetirementSet(t, path, names)

	desktop := NewDesktop(legacyFolderPicker(path))
	recorder := &canvasCurveRecorder{}
	desktop.canvasCurveObserver = recorder.record
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	click("Open Folder")
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	requireDesktopPage(t, desktop, canvasPage)
	click("Assets")
	if rows := desktop.workspace.Assets; len(rows) != len(names) {
		t.Fatalf("opened legacy repository lists %d assets, want %d: %+v", len(rows), len(names), rows)
	}
	for i, name := range names {
		label := assetListItemLabel(int64(i+1), name)
		if row, ok := tester.AccessByRole(ui.RoleButton, label); !ok || row.Offscreen {
			t.Fatalf("legacy image %q is not an independent visible Assets row: %+v", name, row)
		}
	}

	assertIndividualCanvas := func() {
		t.Helper()
		requireDesktopPage(t, desktop, canvasPage)
		fitProjectedCanvas(t, desktop, dispatcher, tester)
		if rows := desktop.workspace.Canvas.Images; len(rows) != len(names) {
			t.Fatalf("Canvas contains %d image rows, want %d: %+v", len(rows), len(names), rows)
		}
		for i := range names {
			nativeCanvasCardBounds(t, tester, findCanvasImage(t, desktop.workspace.Canvas, int64(i+1)))
		}
		var links []string
		for _, edge := range recorder.snapshot() {
			links = append(links, edge.Source+"→"+edge.Target)
		}
		slices.Sort(links)
		if !slices.Equal(links, []string{"1→2", "1→3"}) {
			t.Fatalf("rendered Canvas links = %v, want the original independent endpoints", links)
		}
	}
	click("Collapse Assets shelf")
	assertIndividualCanvas()
	for _, id := range []int64{2, 1} {
		clickCanvasAsset(t, tester, desktop, id, names[id-1])
		if desktop.selectedID != id {
			t.Fatalf("selected image = %d, want individual image %d", desktop.selectedID, id)
		}
	}

	closeDesktopAndWait(t, desktop)
	desktop = NewDesktop(legacyFolderPicker(path))
	desktop.canvasCurveObserver = recorder.record
	dispatcher = newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	tester = ui.NewTester(desktop.View, float32(1200), float32(800))
	tester.Frame()
	if desktop.workspace != nil || len(desktop.recent) != 1 {
		t.Fatalf("Landing after closing repository: workspace=%v recent=%+v", desktop.workspace != nil, desktop.recent)
	}
	recent := desktop.recent[0]
	if recent.Path != path || recent.ImageCount != len(names) {
		t.Fatalf("Recent repository = %+v, want path %q and exactly %d images", recent, path, len(names))
	}
	click(fmt.Sprintf("%s, %s, 3 images, %s", recent.Name, recent.Path, recent.OpenedAt))
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if rows := desktop.workspace.Assets; len(rows) != len(names) {
		t.Fatalf("reopened legacy repository lists %d assets, want %d: %+v", len(rows), len(names), rows)
	}
	assertIndividualCanvas()

	observed, err := sql.Open("sqlite", readOnlySQLiteFileURI(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer observed.Close()
	for i, name := range names {
		want := filepath.Join(path, name)
		var got string
		if err := observed.QueryRow("SELECT file_path FROM images WHERE id = ?", i+1).Scan(&got); err != nil || got != want {
			t.Errorf("persisted image %d path = %q, %v; want %q", i+1, got, err, want)
		}
	}
	for _, check := range []struct{ query, want string }{
		{"SELECT count(*) FROM images", "3"},
		{"SELECT count(*) FROM groups", "0"},
		{"SELECT count(*) FROM images WHERE group_id IS NOT NULL", "0"},
		{"SELECT id||':'||name FROM retired_sets", "11:Legacy pair"},
		{"SELECT group_concat(image_id||':'||group_id) FROM (SELECT * FROM retired_set_members ORDER BY image_id)", "1:11,2:11"},
		{"SELECT group_concat(id||':'||source_image_id||':'||derived_image_id) FROM (SELECT * FROM relationships ORDER BY pairing_order)", "8:1:2,10:1:3"},
		{"SELECT value FROM settings WHERE scope='repo' AND key='undo_history_floor'", "1"},
		{"SELECT kind FROM retired_operation_log WHERE seq=1", "group_existence"},
	} {
		var got string
		if err := observed.QueryRow(check.query).Scan(&got); err != nil || got != check.want {
			t.Errorf("%s = %q, %v; want %q", check.query, got, err, check.want)
		}
	}
}

type legacyFolderPicker string

func (p legacyFolderPicker) PickDirectory(context.Context, string) (string, error) {
	return string(p), nil
}

func seedPreRetirementSet(t *testing.T, path string, names []string) string {
	t.Helper()
	dbPath := filepath.Join(path, ".loom", "db.sqlite")
	if err := os.Mkdir(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	seed, err := sql.Open("sqlite", sqliteFileURI(dbPath, "rwc"))
	if err != nil {
		t.Fatal(err)
	}
	defer seed.Close()
	seed.SetMaxOpenConns(1)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := seed.Exec(sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("PRAGMA foreign_keys=ON; CREATE TABLE schema_migrations (version TEXT PRIMARY KEY)")
	for version := 1; version <= 8; version++ {
		pattern := filepath.Join("..", "internal", "db", "migrations", fmt.Sprintf("%04d_*.sql", version))
		paths, err := filepath.Glob(pattern)
		if err != nil || len(paths) != 1 {
			t.Fatalf("legacy migration %q: %v, %v", pattern, paths, err)
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			t.Fatal(err)
		}
		exec(string(data))
		exec("INSERT INTO schema_migrations VALUES (?)", filepath.Base(paths[0]))
	}
	exec("INSERT INTO groups(id,name,kind) VALUES (11,'Legacy pair','variant')")
	for i, name := range names {
		file := filepath.Join(path, name)
		writePNG(t, file, color.RGBA{R: 50 + uint8(i)*40, A: 255})
		exec("INSERT INTO images(id,file_path,canvas_x,canvas_y,canvas_w,canvas_h,width,height) VALUES (?,?,?,100,96,96,1,1)",
			i+1, file, 80+i*200)
	}
	exec(`UPDATE images SET group_id=11 WHERE id IN (1,2);
		UPDATE groups SET cover_image_id=1 WHERE id=11;
		INSERT INTO relationships(id,source_image_id,derived_image_id,pairing_order,created_at)
		  VALUES (8,1,2,8,'old'),(10,1,3,10,'old');
		INSERT INTO operation_log(seq,kind,forward,inverse,created_at)
		  VALUES (1,'group_existence','{"kind":"group_existence","payload":{}}','{"kind":"group_existence","payload":{}}','old');
		INSERT INTO settings(scope,key,value) VALUES ('repo','undo_cursor','1');`)
	return dbPath
}
