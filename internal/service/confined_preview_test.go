//go:build linux

package service

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestConfinedPreviewFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".loom", "thumbs"), 0755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "source.png")
	if err := os.WriteFile(source, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(dir, ".loom", "thumbs", "7-640-0123456789abcdef.webp")
	if err := os.WriteFile(cache, []byte("preview"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := openConfinedPreview(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	info, err := r.sourceSnapshot(source)
	if err != nil || info.Size() != 6 {
		t.Fatalf("source: %v %v", info, err)
	}
	data, _, err := r.cacheBytes(7, 640, "0123456789abcdef", 7)
	if err != nil || string(data) != "preview" {
		t.Fatalf("cache: %q %v", data, err)
	}
	if _, _, err := r.cacheBytes(7, 640, "0123456789abcdef", 6); err == nil {
		t.Fatal("oversize accepted")
	}
	if _, _, err := r.cacheBytes(7, 640, "../escape", 10); err == nil {
		t.Fatal("unsafe revision accepted")
	}
	if _, err := r.sourceSnapshot(filepath.Join(dir, "..", "outside")); err == nil {
		t.Fatal("outside path accepted")
	}
	if _, err := r.sourceSnapshot("relative.png"); err == nil {
		t.Fatal("relative path accepted")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.sourceSnapshot(source); err == nil {
		t.Fatal("closed root accepted")
	}
}

func TestConfinedPreviewSymlinksAndNonregular(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inside"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("inside", filepath.Join(dir, "inlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "outlink")); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(dir, "fifo"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := openConfinedPreview(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.sourceSnapshot(filepath.Join(dir, "inlink")); err != nil {
		t.Fatalf("in-root symlink: %v", err)
	}
	for _, name := range []string{"outlink", "fifo", "."} {
		if _, err := r.sourceSnapshot(filepath.Join(dir, name)); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
}

type growingReader struct{ first bool }

func (r *growingReader) Read(p []byte) (int, error) {
	if !r.first {
		r.first = true
		return copy(p, []byte("abc")), nil
	}
	return copy(p, []byte("def")), nil
}

func TestConfinedPreviewBoundedRead(t *testing.T) {
	if _, err := readPreviewBytes(&growingReader{}, 3, 3); err == nil {
		t.Fatal("growth accepted")
	}
	if _, err := readPreviewBytes(bytes.NewReader(nil), 0, 3); err == nil {
		t.Fatal("empty accepted")
	}
	if _, err := readPreviewBytes(bytes.NewReader([]byte("ab")), 3, 3); err == nil {
		t.Fatal("shrink accepted")
	}
	if _, err := readPreviewBytes(errorReader{}, 1, 3); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("read error: %v", err)
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestConfinedPreviewCacheLinksAndReplacement(t *testing.T) {
	dir := t.TempDir()
	thumbs := filepath.Join(dir, ".loom", "thumbs")
	if err := os.MkdirAll(thumbs, 0755); err != nil {
		t.Fatal(err)
	}
	r, err := openConfinedPreview(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	name := filepath.Join(thumbs, "7-640-0123456789abcdef.webp")
	inside := filepath.Join(dir, "inside")
	outside := filepath.Join(t.TempDir(), "outside")
	for _, path := range []string{inside, outside} {
		if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../../inside", name); err != nil {
		t.Fatal(err)
	}
	if data, _, err := r.cacheBytes(7, 640, "0123456789abcdef", 4); err != nil || string(data) != "data" {
		t.Fatalf("in-root link: %q %v", data, err)
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, name); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.cacheBytes(7, 640, "0123456789abcdef", 4); err == nil {
		t.Fatal("outside cache symlink accepted")
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(name, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.cacheBytes(7, 640, "0123456789abcdef", 4); err == nil {
		t.Fatal("cache FIFO accepted")
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if data, _, err := r.cacheBytes(7, 640, "0123456789abcdef", 4); err != nil || string(data) != "new" {
		t.Fatalf("replacement: %q %v", data, err)
	}
}

type appendOnRead struct {
	file     *os.File
	path     string
	appended bool
}

func (r *appendOnRead) Read(p []byte) (int, error) {
	if !r.appended {
		r.appended = true
		f, err := os.OpenFile(r.path, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return 0, err
		}
		_, err = f.Write([]byte("growth"))
		closeErr := f.Close()
		if err != nil {
			return 0, err
		}
		if closeErr != nil {
			return 0, closeErr
		}
	}
	return r.file.Read(p)
}

func TestConfinedPreviewRealFileGrowth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache")
	if err := os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := readPreviewBytes(&appendOnRead{file: f, path: path}, 3, 3); err == nil {
		t.Fatal("file growth accepted")
	}
}

func TestConfinedPreviewCacheHierarchyEscape(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "thumbs"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "thumbs", "7-640-0123456789abcdef.webp"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, ".loom")); err != nil {
		t.Fatal(err)
	}
	r, err := openConfinedPreview(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, _, err := r.cacheBytes(7, 640, "0123456789abcdef", 4); err == nil {
		t.Fatal("escaping cache directory accepted")
	}
}

func TestConfinedPreviewReplacementDuringRead(t *testing.T) {
	dir := t.TempDir()
	thumbs := filepath.Join(dir, ".loom", "thumbs")
	if err := os.MkdirAll(thumbs, 0755); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(thumbs, "7-640-0123456789abcdef.webp")
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(cache, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := openConfinedPreview(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	opened, resume := make(chan struct{}), make(chan struct{})
	r.afterOpen = func() { close(opened); <-resume }
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	go func() { data, _, err := r.cacheBytes(7, 640, "0123456789abcdef", 20); done <- result{data, err} }()
	<-opened
	if err := os.Rename(cache, cache+".old"); err != nil {
		close(resume)
		t.Fatal(err)
	}
	if err := os.Symlink(outside, cache); err != nil {
		close(resume)
		t.Fatal(err)
	}
	close(resume)
	got := <-done
	if got.err == nil || len(got.data) != 0 {
		t.Fatalf("replacement returned %q, %v", got.data, got.err)
	}
}

func TestConfinedPreviewSourceOpenHandleSnapshot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source")
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := openConfinedPreview(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	opened, resume := make(chan struct{}), make(chan struct{})
	r.afterOpen = func() { close(opened); <-resume }
	type result struct {
		info os.FileInfo
		err  error
	}
	done := make(chan result, 1)
	go func() { info, err := r.sourceSnapshot(path); done <- result{info, err} }()
	<-opened
	if err := os.Rename(path, path+".old"); err != nil {
		close(resume)
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		close(resume)
		t.Fatal(err)
	}
	close(resume)
	got := <-done
	if got.err != nil || got.info.Size() != 3 {
		t.Fatalf("old handle snapshot: %v %v", got.info, got.err)
	}
}

func TestConfinedPreviewDeviceRejected(t *testing.T) {
	info, err := os.Stat("/dev/null")
	if err != nil || info.Mode()&os.ModeDevice == 0 {
		t.Skip("character device unavailable")
	}
	r, err := openConfinedPreview("/dev")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.sourceSnapshot("/dev/null"); err == nil {
		t.Fatal("device accepted")
	}
	if file, err := openPreviewFile(r, "null"); err == nil {
		file.Close()
		t.Fatal("device opened for reading")
	}
}

func TestConfinedPreviewProcUnavailable(t *testing.T) {
	dir := t.TempDir()
	thumbs := filepath.Join(dir, ".loom", "thumbs")
	if err := os.MkdirAll(thumbs, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(thumbs, "7-640-0123456789abcdef.webp"), []byte("cache"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := openConfinedPreview(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.openProc = func() (int, error) { return -1, unix.ENOENT }
	data, _, err := r.cacheBytes(7, 640, "0123456789abcdef", 10)
	if !errors.Is(err, unix.ENOENT) || len(data) != 0 {
		t.Fatalf("proc unavailable: %q %v", data, err)
	}
}
