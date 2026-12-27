package service

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/bmp"

	"loom/internal/store"
)

func TestPickerLinkBypassesClipboardByteLimits(t *testing.T) {
	repoPath, sourceDir := t.TempDir(), t.TempDir()
	settings := &SettingsService{}
	if err := settings.Set(repoPath, importModeSetting, importLink); err != nil {
		t.Fatal(err)
	}
	const width, height = 5000, 4000
	const fileSize = 54 + 3*width*height // Four files are over the 200 MiB batch limit.
	var paths []string
	var entries []os.FileInfo
	for i := range 4 {
		path := filepath.Join(sourceDir, fmt.Sprintf("picked-%d.bmp", i))
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		// Valid uncompressed 24-bit BMP; the zero-filled pixel payload can
		// be represented by a hole so the fixture needs only a header write.
		var header [54]byte
		copy(header[:], "BM")
		for offset, value := range map[int]uint32{2: fileSize, 10: 54, 14: 40, 18: width, 22: height, 26: 24<<16 | 1} {
			binary.LittleEndian.PutUint32(header[offset:], value)
		}
		if _, err := file.Write(header[:]); err != nil {
			t.Fatal(err)
		}
		if err := file.Truncate(fileSize); err != nil {
			t.Fatal(err)
		}
		if _, err := file.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		if config, err := bmp.DecodeConfig(file); err != nil || config.Width != width || config.Height != height {
			t.Fatalf("invalid large BMP header: %+v / %v", config, err)
		}
		info, err := file.Stat()
		if closeErr := file.Close(); err != nil || closeErr != nil {
			t.Fatalf("large BMP stat: %v / %v", err, closeErr)
		}
		entries = append(entries, info)
		paths = append(paths, path)
	}
	existing := filepath.Join(repoPath, filepath.Base(paths[0]))
	if err := os.WriteFile(existing, []byte("keep existing file"), 0o600); err != nil {
		t.Fatal(err)
	}
	ids, err := ImportPickedMedia(repoPath, paths)
	if err != nil || len(ids) != len(paths) {
		t.Fatalf("large picker Link: ids=%v err=%v", ids, err)
	}
	for i, id := range ids {
		asset, err := (&ImageService{}).GetImage(repoPath, id)
		want := filepath.Join(repoPath, filepath.Base(paths[i]))
		if i == 0 {
			want = filepath.Join(repoPath, "picked-0 (1).bmp")
		}
		if err != nil || asset == nil || asset.FilePath != want {
			t.Fatalf("wrong registered file: %+v / %v, want %q", asset, err, want)
		}
		inside, err := os.Stat(want)
		if err != nil || !os.SameFile(entries[i], inside) || inside.Size() != fileSize {
			t.Fatalf("published entry does not reference the selected source: %+v / %v", inside, err)
		}
		original, err := os.Stat(paths[i])
		if err != nil || !os.SameFile(entries[i], original) || original.Size() != fileSize || !original.ModTime().Equal(entries[i].ModTime()) {
			t.Fatalf("Picker Link changed the source: %+v / %v", original, err)
		}
	}
	expectImportBytes(t, existing, "keep existing file")
	if err := settings.Set(repoPath, importModeSetting, importCopy); err != nil {
		t.Fatal(err)
	}
	copied, err := ImportPickedMedia(repoPath, paths)
	if err != nil || len(copied) != len(paths) {
		t.Fatalf("large picker Copy: ids=%v err=%v", copied, err)
	}
	for i, id := range copied {
		asset, err := (&ImageService{}).GetImage(repoPath, id)
		if err != nil || asset == nil {
			t.Fatalf("copied asset %d: %v", id, err)
		}
		info, err := os.Stat(asset.FilePath)
		if err != nil || info.Size() != fileSize || os.SameFile(entries[i], info) {
			t.Fatalf("Copy did not publish detached original-size bytes: %v / %v", info, err)
		}
	}
}

func TestNativeLinkRollsBackWhenEarlierSourceChanges(t *testing.T) {
	repoPath, paths := makeImportModeFixture(t, t.TempDir(), "first.png", "second.png")
	var snapshots []nativeImportSource
	for _, path := range paths {
		snapshot, err := snapshotNativeLinkSource(path)
		if err != nil {
			t.Fatal(err)
		}
		snapshots = append(snapshots, snapshot)
	}
	// Force the hardlink fallback on every OS. Change the first file after
	// its link was published and ensure the entire batch is rolled back.
	hardlink := func(source, target string) error {
		if source == paths[1] {
			if err := os.WriteFile(paths[0], []byte("changed after publication"), 0o600); err != nil {
				return err
			}
		}
		return os.Link(source, target)
	}
	ids, err := importPreparedBatch(repoPath, nil, snapshots, importLink, false, 0, 0, importCopyUnproven,
		func(_, _ string) error { return errors.ErrUnsupported }, hardlink)
	if len(ids) != 0 || err == nil || !strings.Contains(err.Error(), "link source changed") {
		t.Fatalf("changed source was accepted: ids=%v err=%v", ids, err)
	}
	for _, path := range paths {
		expectAbsentImport(t, filepath.Join(repoPath, filepath.Base(path)))
	}
	expectImportBytes(t, paths[0], "changed after publication")
	expectImportBytes(t, paths[1], "second.png")
	anchorDir := filepath.Join(repoPath, ".loom", "import-anchors")
	if entries, err := os.ReadDir(anchorDir); err != nil || len(entries) != 0 {
		t.Fatalf("rollback retained anchor entries %v: %v", entries, err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	var outstanding int
	if err := repo.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM import_batch_intents) + (SELECT COUNT(*) FROM images)`).Scan(&outstanding); err != nil || outstanding != 0 {
		t.Fatalf("rollback retained images or intents: %d / %v", outstanding, err)
	}
}

func TestWindowsImportLinkDriveSpelling(t *testing.T) {
	for given, want := range map[string]string{
		`\\?\c:\pictures\asset.bmp`: `C:\pictures\asset.bmp`,
		`c:\pictures\asset.bmp`:     `C:\pictures\asset.bmp`,
		`\\server\share\asset.bmp`:  `\\server\share\asset.bmp`,
		`\\?\UNC\host\share\a.bmp`:  `\\?\UNC\host\share\a.bmp`,
		`\\?\C:relative.bmp`:        `\\?\C:relative.bmp`,
	} {
		if got := windowsImportLinkDrive(given); got != want {
			t.Errorf("Windows path spelling %q: got %q, want %q", given, got, want)
		}
	}
}
