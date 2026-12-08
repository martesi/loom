//go:build windows

package service

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsConfinedPreviewSourceMetadataOnly(t *testing.T) {
	repo, root, id, _, _ := snapshotFixture(t)
	source, err := openPreviewSource(root, "source.png")
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if info, err := source.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		t.Fatalf("source metadata is unavailable: %v, %v", info, err)
	}
	if n, err := source.Read(make([]byte, 1)); n != 0 || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("metadata handle could read source content: n=%d, err=%v", n, err)
	}
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	request := PreviewRequest{ImageID: id, Tier: 640}
	if result, err := session.Lookup(context.Background(), request); err != nil || result.Outcome != PreviewReady || result.Image == nil {
		t.Fatalf("cached WebP did not decode: %+v, %v", result, err)
	}
}

func TestWindowsConfinedPreviewRejectsJunctions(t *testing.T) {
	const cacheName = "7-640-0123456789abcdef.webp"
	for _, alternate := range []string{"outside", "inside"} {
		t.Run(alternate, func(t *testing.T) {
			path := t.TempDir()
			target := filepath.Join(path, "alternate")
			if alternate == "outside" {
				target = t.TempDir()
			}
			if err := os.MkdirAll(filepath.Join(target, "thumbs"), 0o700); err != nil {
				t.Fatal(err)
			}
			for _, leaf := range []string{"source.png", filepath.Join("thumbs", cacheName)} {
				if err := os.WriteFile(filepath.Join(target, leaf), []byte("fixture"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// The junction itself and both trees are disposable test fixtures.
			previewJunction(t, filepath.Join(path, ".loom"), target)
			if info, err := os.Stat(filepath.Join(path, ".loom", "thumbs", cacheName)); err != nil || !info.Mode().IsRegular() {
				t.Fatalf("fixture junction does not resolve to a real file: %v, %v", info, err)
			}
			root, err := openConfinedPreview(path)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			for _, open := range []func() error{
				func() error { _, err := root.sourceSnapshot(filepath.Join(path, ".loom", "source.png")); return err },
				func() error { _, _, err := root.cacheBytes(7, 640, "0123456789abcdef", 32); return err },
			} {
				if err := open(); err == nil || errors.Is(err, os.ErrNotExist) {
					t.Fatalf("junction was read or classified as missing: %v", err)
				}
			}
		})
	}
}

func TestWindowsConfinedPreviewRejectsAmbiguousFiles(t *testing.T) {
	path := t.TempDir()
	source := filepath.Join(path, "source.png")
	if err := os.WriteFile(source, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(source, filepath.Join(path, "alias.png")); err != nil {
		t.Fatal(err)
	}
	root, err := openConfinedPreview(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, name := range []string{"source.png", "alias.png", "source.png:stream", "source.png.", "source.png ", "source?.png", "source\t.png", "NUL"} {
		file, err := openPreviewFile(root, name)
		if file != nil {
			file.Close()
		}
		if !errors.Is(err, errInvalidPreviewFile) {
			t.Errorf("ambiguous file %q: %v", name, err)
		}
	}
}

func TestWindowsConfinedPreviewPinsCacheAncestorsUntilLeafOpen(t *testing.T) {
	path := t.TempDir()
	loom := filepath.Join(path, ".loom")
	thumbs := filepath.Join(loom, "thumbs")
	if err := os.MkdirAll(thumbs, 0o700); err != nil {
		t.Fatal(err)
	}
	name, err := previewCacheName(1, 640, "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, name), []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	ancestors := []string{loom, thumbs}
	requestDeleteAccess := func(path string) error {
		p, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		handle, err := windows.CreateFile(p, windows.DELETE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if err != nil {
			return err
		}
		return windows.CloseHandle(handle)
	}
	for _, dir := range ancestors {
		if err := requestDeleteAccess(dir); err != nil {
			t.Fatalf("fixture does not normally grant directory delete access: %v", err)
		}
	}
	root, err := openConfinedPreview(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	checked := false
	root.beforeWindowsLeaf = func() {
		for _, dir := range ancestors {
			if err := requestDeleteAccess(dir); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
				t.Errorf("cache ancestor %q was not pinned through the leaf open: %v", dir, err)
			}
		}
		checked = true
	}
	file, err := openPreviewFile(root, name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if !checked {
		t.Fatal("cache ancestor handles were not inspected during the real open")
	}
	for _, dir := range ancestors {
		if err := requestDeleteAccess(dir); err != nil {
			t.Fatalf("cache ancestor handle leaked after leaf open: %v", err)
		}
	}
}

// A directory junction does not need the Create Symbolic Links privilege.
func previewJunction(t *testing.T, path, target string) {
	t.Helper()
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	info, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(info, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(path); err != nil {
			t.Errorf("remove fixture junction: %v", err)
		}
	})
	defer windows.CloseHandle(handle)
	substitute, err := windows.UTF16FromString(`\??\` + target)
	if err != nil {
		t.Fatal(err)
	}
	printName, err := windows.UTF16FromString(target)
	if err != nil {
		t.Fatal(err)
	}
	// REPARSE_DATA_BUFFER's mount-point payload holds both NUL-terminated
	// UTF-16 names. Lengths omit NUL; offsets are relative to PathBuffer.
	data := make([]byte, 16)
	binary.LittleEndian.PutUint32(data, windows.IO_REPARSE_TAG_MOUNT_POINT)
	binary.LittleEndian.PutUint16(data[4:], uint16(8+2*(len(substitute)+len(printName))))
	binary.LittleEndian.PutUint16(data[10:], uint16(2*(len(substitute)-1)))
	binary.LittleEndian.PutUint16(data[12:], uint16(2*len(substitute)))
	binary.LittleEndian.PutUint16(data[14:], uint16(2*(len(printName)-1)))
	for _, units := range [][]uint16{substitute, printName} {
		for _, unit := range units {
			data = binary.LittleEndian.AppendUint16(data, unit)
		}
	}
	var returned uint32
	if err := windows.DeviceIoControl(handle, windows.FSCTL_SET_REPARSE_POINT, &data[0], uint32(len(data)), nil, 0, &returned, nil); err != nil {
		t.Fatal(err)
	}
}
