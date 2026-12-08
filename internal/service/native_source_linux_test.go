package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestClipboardCopyRejectsFIFOAtOpenBoundary(t *testing.T) {
	dir := t.TempDir()
	name := "changed.png"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("regular file"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if info, err := root.Stat(name); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("fixture source must begin as regular media: %v", err)
	}
	replaceWithFIFO(t, path)
	assertRejectsFIFOWithoutWaiting(t, path, func() error {
		f, _, err := openRegularNativeSource(root, name)
		if f != nil {
			_ = f.Close()
		}
		return err
	})
}

func TestNativeImportRejectsFIFOAfterSourceValidation(t *testing.T) {
	repoPath := t.TempDir()
	path := filepath.Join(t.TempDir(), "picked.png")
	if err := os.WriteFile(path, []byte("regular picked media"), 0o600); err != nil {
		t.Fatal(err)
	}
	selected, err := prepareNativeSource(repoPath, path, false, false)
	if err != nil {
		t.Fatalf("fixture must pass the normal native picker validation: %v", err)
	}
	replaceWithFIFO(t, selected)
	assertRejectsFIFOWithoutWaiting(t, selected, func() error {
		_, _, err := readNativeImportSource(selected, maxClipboardItemBytes)
		return err
	})
}

func replaceWithFIFO(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertRejectsFIFOWithoutWaiting(t *testing.T, path string, open func() error) {
	t.Helper()
	opened := make(chan error, 1)
	go func() { opened <- open() }()
	select {
	case err := <-opened:
		if err == nil {
			t.Fatal("opened the replacement FIFO as media")
		}
	case <-time.After(2 * time.Second):
		// Release a regressing blocking opener before cleaning the fixture.
		if writer, err := unix.Open(path, unix.O_WRONLY|unix.O_NONBLOCK, 0); err == nil {
			_ = unix.Close(writer)
		}
		t.Fatal("opening the replacement FIFO waited for a writer")
	}
}
