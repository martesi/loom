package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"loom/internal/store"
)

func TestLibraryPairedIncludesTrashedRelationships(t *testing.T) {
	path, repo, ids := graphFixture(t)
	if _, err := repo.DB.Exec(`
		INSERT INTO relationships(source_image_id, derived_image_id) VALUES
			(?, ?), (?, ?), (?, ?)`,
		ids[0], ids[1], ids[0], ids[2], ids[2], ids[3]); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`UPDATE relationships SET created_at = NULL WHERE source_image_id = ? AND derived_image_id = ?`, ids[0], ids[2]); err != nil {
		t.Fatal(err)
	}
	activeEdges, err := repo.ListRelationships()
	if err != nil {
		t.Fatal(err)
	}
	legacyTimestampRead := false
	for _, edge := range activeEdges {
		if edge.SourceImageID == ids[0] && edge.DerivedImageID == ids[2] {
			legacyTimestampRead = edge.CreatedAt == nil
		}
	}
	if !legacyTimestampRead {
		t.Fatalf("legacy relationship was not read with a NULL timestamp: %+v", activeEdges)
	}
	imageService := &ImageService{}
	for _, id := range ids[2:] {
		if err := imageService.TrashImage(path, id); err != nil {
			t.Fatal(err)
		}
	}

	service := &LibraryService{}
	all, err := service.ListImages(path, LibraryQuery{Status: "all"})
	if err != nil {
		t.Fatal(err)
	}
	paired := make(map[int64]bool, len(all))
	trashed := make(map[int64]bool, len(all))
	for _, row := range all {
		paired[row.ID] = row.Paired
		trashed[row.ID] = row.Trashed
	}
	for _, id := range ids[:4] {
		if !paired[id] {
			t.Errorf("asset %d paired = %v, trashed = %v", id, paired[id], trashed[id])
		}
	}
	if !trashed[ids[2]] || !trashed[ids[3]] {
		t.Fatalf("trashed endpoints not returned as trashed: %v", trashed)
	}

	activeEdges, err = repo.ListRelationships()
	if err != nil {
		t.Fatal(err)
	}
	if len(activeEdges) != 1 || activeEdges[0].SourceImageID != ids[0] || activeEdges[0].DerivedImageID != ids[1] {
		t.Fatalf("active-canvas relationships changed: %+v", activeEdges)
	}

	if err := imageService.RestoreImage(path, ids[2]); err != nil {
		t.Fatal(err)
	}
	active, err := service.ListImages(path, LibraryQuery{Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	activeIDs := make(map[int64]bool, len(active))
	for _, row := range active {
		activeIDs[row.ID] = true
		if row.ID == ids[0] || row.ID == ids[1] || row.ID == ids[2] {
			if !row.Paired {
				t.Errorf("restored/active related asset %d marked unpaired", row.ID)
			}
		}
	}
	for _, id := range ids[:3] {
		if !activeIDs[id] {
			t.Errorf("restored active asset %d missing from active results", id)
		}
	}
}

func TestLibraryListImagesContextPreservesRowsAndOrdering(t *testing.T) {
	path, repo, ids := graphFixture(t)
	createdAt := []string{
		"2020-01-01T00:00:00Z",
		"2022-01-01T00:00:00Z",
		"2025-01-01T00:00:00Z",
		"2023-01-01T00:00:00Z",
	}
	for i, id := range ids {
		if _, err := repo.DB.Exec(`UPDATE images SET created_at = ? WHERE id = ?`, createdAt[i], id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.DB.Exec(`UPDATE images SET archived = 1 WHERE id = ?`, ids[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`UPDATE images SET trashed = 1 WHERE id = ?`, ids[2]); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(path, "3.png")); err != nil {
		t.Fatal(err)
	}
	alpha, err := repo.FindOrCreateTag("alpha")
	if err != nil {
		t.Fatal(err)
	}
	zeta, err := repo.FindOrCreateTag("zeta")
	if err != nil {
		t.Fatal(err)
	}
	for _, tagID := range []int64{zeta, alpha} {
		if _, err := repo.AddImageTag(ids[0], tagID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.DB.Exec(`
		INSERT INTO relationships(source_image_id, derived_image_id, pairing_order) VALUES
			(?, ?, 2), (?, ?, 1)`, ids[0], ids[1], ids[2], ids[0]); err != nil {
		t.Fatal(err)
	}

	service := &LibraryService{}
	all, err := ListImagesContext(context.Background(), path, LibraryQuery{Status: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := libraryRowIDs(all), []int64{ids[2], ids[3], ids[1], ids[0]}; !reflect.DeepEqual(got, want) {
		t.Fatalf("all asset ordering = %v, want %v", got, want)
	}
	rowsByID := make(map[int64]LibraryRow, len(all))
	for _, row := range all {
		rowsByID[row.ID] = row
	}
	if !reflect.DeepEqual(rowsByID[ids[0]].Tags, []string{"alpha", "zeta"}) {
		t.Fatalf("tag order = %v, want [alpha zeta]", rowsByID[ids[0]].Tags)
	}
	for _, id := range ids[:3] {
		if !rowsByID[id].Paired {
			t.Errorf("related image %d is not marked paired", id)
		}
	}
	if rowsByID[ids[3]].Paired {
		t.Errorf("unrelated missing image %d is marked paired", ids[3])
	}
	if !rowsByID[ids[3]].Missing || rowsByID[ids[0]].Missing || rowsByID[ids[1]].Missing || rowsByID[ids[2]].Missing {
		t.Fatalf("missing-file flags = %v", map[int64]bool{
			ids[0]: rowsByID[ids[0]].Missing, ids[1]: rowsByID[ids[1]].Missing,
			ids[2]: rowsByID[ids[2]].Missing, ids[3]: rowsByID[ids[3]].Missing,
		})
	}
	if !rowsByID[ids[1]].Archived || !rowsByID[ids[2]].Trashed {
		t.Fatalf("archive/trash flags changed: archived=%v trashed=%v", rowsByID[ids[1]].Archived, rowsByID[ids[2]].Trashed)
	}

	for _, test := range []struct {
		status string
		want   []int64
	}{
		{status: "active", want: []int64{ids[3], ids[0]}},
		{status: "archived", want: []int64{ids[1]}},
		{status: "trashed", want: []int64{ids[2]}},
	} {
		rows, err := service.ListImages(path, LibraryQuery{Status: test.status})
		if err != nil {
			t.Fatalf("ListImages(%q): %v", test.status, err)
		}
		if got := libraryRowIDs(rows); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s asset IDs = %v, want %v", test.status, got, test.want)
		}
	}
	filtered, err := ListImagesContext(context.Background(), path, LibraryQuery{Status: "active", TagID: alpha})
	if err != nil || !reflect.DeepEqual(libraryRowIDs(filtered), []int64{ids[0]}) {
		t.Fatalf("tag-filtered active IDs = %v, err=%v", libraryRowIDs(filtered), err)
	}

	wrapped, err := service.ListImages(path, LibraryQuery{Status: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(wrapped, all) {
		t.Fatal("Wails-bound ListImages differs from the Background context helper")
	}
}

func TestLibraryAssetsBeyondSQLiteBindLimit(t *testing.T) {
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	const activeCount = 32767 // One more than the bundled SQLite bind limit.
	if _, err := repo.DB.ExecContext(t.Context(), `
		WITH RECURSIVE seq(n) AS (VALUES (1) UNION ALL SELECT n + 1 FROM seq WHERE n < ? + 3)
		INSERT INTO images(id, file_path, archived, trashed, import_undone, canvas_x, canvas_y, created_at)
		SELECT n, ? || n || '.png', n = ? + 1, n = ? + 2, n = ? + 3,
			CASE WHEN n = ? THEN 0 END, CASE WHEN n = ? THEN 0 END, '2026-01-01T00:00:00Z'
		FROM seq`, activeCount, filepath.Join(repo.Path, "asset-"), activeCount, activeCount, activeCount, activeCount, activeCount); err != nil {
		t.Fatal(err)
	}
	// Older catalogs can contain both TEXT and BLOB tags, including bytes
	// that cannot make a round trip through JSON strings.
	invalidText := string([]byte{0xff, 0x80, 'x'})
	for _, name := range []any{"zeta, \"quoted\"", "alpha", "", invalidText, []byte{0}, []byte("alpha")} {
		var id int64
		if err := repo.DB.QueryRowContext(t.Context(), `INSERT INTO tags(name) VALUES (?) RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.AddImageTag(activeCount, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.DB.ExecContext(t.Context(), `INSERT INTO relationships(source_image_id, derived_image_id) VALUES (?, ?)`, activeCount, activeCount+2); err != nil {
		t.Fatal(err)
	}
	list := func(query LibraryQuery) []LibraryRow {
		t.Helper()
		rows, err := ReadLibraryImagesContext(t.Context(), repo.Path, query)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	active := list(LibraryQuery{Status: "active"})
	if len(active) != activeCount {
		t.Fatalf("active count = %d, want %d", len(active), activeCount)
	}
	for i, row := range active {
		if id := int64(activeCount - i); row.ID != id {
			t.Fatalf("asset %d = %d, want %d", i, row.ID, id)
		}
	}
	if row := active[0]; !row.Placed || !row.Paired || !reflect.DeepEqual(row.Tags, []string{"", "alpha", "zeta, \"quoted\"", invalidText, "\x00", "alpha"}) {
		t.Fatalf("active row lost metadata: %+v", row)
	}
	if row := active[1]; row.Paired || row.Tags == nil || len(row.Tags) != 0 {
		t.Fatalf("untagged, unpaired row = %+v", row)
	}
	alpha, err := repo.FindOrCreateTag("alpha")
	if err != nil {
		t.Fatal(err)
	}
	filtered := list(LibraryQuery{Status: "active", Placement: "placed", Search: "quoTED", TagID: alpha})
	if len(filtered) != 1 || !reflect.DeepEqual(filtered[0].Tags, active[0].Tags) || filtered[0].ID != activeCount {
		t.Fatalf("filtered assets did not retain all tags: %+v", filtered)
	}
	if rows := list(LibraryQuery{Status: "trashed"}); len(rows) != 1 || !rows[0].Paired || !rows[0].Trashed || rows[0].ID != activeCount+2 {
		t.Fatalf("trashed endpoint lost pairing or visibility: %+v", rows)
	}
	if rows := list(LibraryQuery{Status: "archived"}); len(rows) != 1 || !rows[0].Archived || rows[0].ID != activeCount+1 {
		t.Fatalf("archived status changed: %+v", rows)
	}
	hiddenName := "asset-" + strconv.Itoa(activeCount+3) + ".png"
	if hidden := list(LibraryQuery{Status: "all", Search: hiddenName}); len(hidden) != 0 {
		t.Fatalf("all-assets search exposed the undone import: %+v", hidden)
	}
}

func TestLibraryListImagesContextReturnsNoPartialRowsAfterGatedRealStat(t *testing.T) {
	path, _, _ := graphFixture(t)
	eligibleRows, err := ListImagesContext(context.Background(), path, LibraryQuery{Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if len(eligibleRows) < 3 {
		t.Fatalf("independent active Assets query returned %d rows, want at least three", len(eligibleRows))
	}
	expectedPaths := make([]string, len(eligibleRows))
	for i, row := range eligibleRows {
		expectedPaths[i] = row.FilePath
	}

	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	var releaseOnce sync.Once
	openGate := func() { releaseOnce.Do(func() { close(release) }) }
	type statResult struct {
		ctx  context.Context
		path string
		info os.FileInfo
		err  error
	}
	entered := make(chan statResult, 1)
	var statsMu sync.Mutex
	var stats []statResult
	done := make(chan struct{})
	result := make(chan struct {
		rows []LibraryRow
		err  error
	}, 1)
	t.Cleanup(func() {
		cancel()
		openGate()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("Assets list goroutine did not join after releasing the real-stat gate")
		}
	})
	go func() {
		defer close(done)
		rows, err := ListImagesContextWithAfterStat(ctx, path, LibraryQuery{Status: "active"}, func(ctx context.Context, path string, info os.FileInfo, statErr error) {
			current := statResult{ctx: ctx, path: path, info: info, err: statErr}
			statsMu.Lock()
			stats = append(stats, current)
			call := len(stats)
			statsMu.Unlock()
			if call == 2 {
				entered <- current
				<-release
			}
		})
		result <- struct {
			rows []LibraryRow
			err  error
		}{rows: rows, err: err}
	}()
	var gatedStat statResult
	select {
	case gatedStat = <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("Assets list did not reach the second real stat gate")
	}
	if gatedStat.ctx != ctx || gatedStat.info == nil || gatedStat.err != nil {
		t.Fatalf("second real stat result = path %q info %v err %v, context match=%v", gatedStat.path, gatedStat.info, gatedStat.err, gatedStat.ctx == ctx)
	}
	if gatedStat.path != expectedPaths[1] {
		t.Fatalf("second real os.Stat path = %q, independent active Assets order has %q second", gatedStat.path, expectedPaths[1])
	}
	cancel()
	select {
	case got := <-result:
		t.Fatalf("list returned while its synchronous post-stat gate was held: rows=%v err=%v", libraryRowIDs(got.rows), got.err)
	default:
	}
	openGate()
	select {
	case got := <-result:
		if !errors.Is(got.err, context.Canceled) || got.rows != nil {
			t.Fatalf("canceled list = rows %v, err %v; want nil partial results and context.Canceled", libraryRowIDs(got.rows), got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled Assets list did not finish after the stat return was released")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Assets list goroutine did not finish after returning its result")
	}
	statsMu.Lock()
	gotStats := append([]statResult(nil), stats...)
	statsMu.Unlock()
	if len(gotStats) != 2 {
		t.Fatalf("canceled Assets list completed %d real os.Stat calls, want exactly two and no later row", len(gotStats))
	}
	for i, stat := range gotStats {
		if stat.path != expectedPaths[i] || stat.info == nil || stat.err != nil {
			t.Errorf("real os.Stat result %d = path %q info %v err %v, want eligible path %q", i+1, stat.path, stat.info, stat.err, expectedPaths[i])
		}
	}
}

func TestLibraryListImagesContextRejectsPreCanceledRequestBeforeBootstrap(t *testing.T) {
	path := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rows, err := ListImagesContext(ctx, path, LibraryQuery{Status: "all"})
	if !errors.Is(err, context.Canceled) || rows != nil {
		t.Fatalf("pre-canceled list = rows %v, err %v", libraryRowIDs(rows), err)
	}
	if _, err := os.Stat(filepath.Join(path, ".loom")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pre-canceled request bootstrapped repository metadata: %v", err)
	}
}

func libraryRowIDs(rows []LibraryRow) []int64 {
	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids
}
