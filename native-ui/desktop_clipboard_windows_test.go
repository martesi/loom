package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestMain(m *testing.M) {
	if os.Getenv("LOOM_TEST_NATIVE_CLIPBOARD") != "1" {
		os.Exit(m.Run())
	}
	// Run the desktop loop on the main thread; tests call the real clipboard
	// from a goroutine, just like the application.
	result := make(chan int, 1)
	mygo.App.WhenReady(func() {
		go func() {
			result <- m.Run()
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	select {
	case code := <-result:
		os.Exit(code)
	default:
		fmt.Fprintln(os.Stderr, "MyGo quit before the clipboard test finished")
		os.Exit(1)
	}
}

func TestWindowsNativeClipboardPaste(t *testing.T) {
	// This overwrites the system clipboard. Use only on a disposable runner.
	if os.Getenv("LOOM_TEST_NATIVE_CLIPBOARD") != "1" {
		t.Skip("set LOOM_TEST_NATIVE_CLIPBOARD=1 on a disposable Windows runner")
	}
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "移动 sample.png"), filepath.Join(dir, "keep.txt")}
	for _, name := range paths {
		if err := os.WriteFile(name, []byte(filepath.Base(name)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name     string
		effect   uint32
		rejected bool
	}{
		{name: "cut", effect: 2, rejected: true},
		{name: "copy", effect: 1},
		{name: "missing-effect"},
		{name: "ambiguous-effect", effect: 3, rejected: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeWindowsPasteClipboard(t, paths, tc.effect)
			got, err := (mygoFileClipboard{}).ReadFiles()
			if tc.rejected {
				if len(got) != 0 || !errors.Is(err, errClipboardCut) {
					t.Fatalf("expected Cut rejection, got paths=%q err=%v", got, err)
				}
				return
			}
			if err != nil || !slices.Equal(got, paths) {
				t.Fatalf("clipboard read = %q (%v), want %q", got, err, paths)
			}
		})
	}
}

func writeWindowsPasteClipboard(t *testing.T, paths []string, effect uint32) {
	t.Helper()
	input, err := json.Marshal(struct {
		Paths  []string `json:"paths"`
		Effect uint32   `json:"effect"`
	}{Paths: paths, Effect: effect})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command", `
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
[Console]::InputEncoding = [Text.Encoding]::UTF8
$item = [Console]::In.ReadToEnd() | ConvertFrom-Json
$data = New-Object System.Windows.Forms.DataObject
$data.SetData([System.Windows.Forms.DataFormats]::FileDrop, $false, [string[]]$item.paths)
if ($item.effect -ne 0) {
    $bytes = [BitConverter]::GetBytes([uint32]$item.effect)
    $stream = [System.IO.MemoryStream]::new($bytes)
    $data.SetData('Preferred DropEffect', $false, $stream)
}
[System.Windows.Forms.Clipboard]::SetDataObject($data, $true, 10, 100)
`)
	cmd.Stdin = strings.NewReader(string(input))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("populate Windows clipboard: %v: %s", err, out)
	}
}
