//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/media"
)

func TestCompressionCopyConflictActions(t *testing.T) {
	for _, action := range []CompressionCopyAction{CompressionAsk, CompressionKeepBoth, CompressionSkip, CompressionReplace} {
		t.Run(string(action), func(t *testing.T) {
			path, asset := lightboxExportFixture(t)
			source, err := os.ReadFile(asset.FilePath)
			if err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(path, "original.jpg")
			old := []byte("existing output")
			if err := os.WriteFile(dest, old, 0600); err != nil {
				t.Fatal(err)
			}
			plans, err := PlanCompressionCopies(t.Context(), path, []LibraryRow{asset}, ".jpg")
			if err != nil || len(plans) != 1 || !plans[0].Exists || !plans[0].CanReplace {
				t.Fatalf("conflict plan: %+v, %v", plans, err)
			}
			request := MediaTranscodeRequest{TargetExt: ".jpg"}
			encoded := []byte("new compressed bytes")
			calls := 0
			ids, err := compressInspectorCopy(t.Context(), path, asset, request, plans[0], action, nil,
				func(_ context.Context, _, target string, _ media.TranscodeOptions) error {
					calls++
					return os.WriteFile(target, encoded, 0600)
				})
			read := func(file string, want []byte) {
				t.Helper()
				if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, want) {
					t.Fatalf("%s = %q, %v; want %q", filepath.Base(file), got, err, want)
				}
			}
			switch action {
			case CompressionAsk:
				if !errors.Is(err, ErrCompressionDestinationChanged) || calls != 0 || len(ids) != 0 {
					t.Fatalf("unanswered conflict encoded or published: %v / %d / %v", ids, calls, err)
				}
				read(dest, old)
			case CompressionSkip:
				if err != nil || calls != 0 || len(ids) != 0 {
					t.Fatalf("skip encoded or published: %v / %d / %v", ids, calls, err)
				}
				read(dest, old)
			case CompressionKeepBoth, CompressionReplace:
				if err != nil || len(ids) != 1 || ids[0] == asset.ID || calls != 1 {
					t.Fatalf("copy failed or used original ID: %v / %d / %v", ids, calls, err)
				}
				if action == CompressionKeepBoth {
					read(dest, old)
					read(filepath.Join(path, "original (1).jpg"), encoded)
				} else {
					read(dest, encoded)
					if result, err := (&UndoService{}).Undo(path); err != nil || !result.Applied {
						t.Fatalf("undo replacement: %+v / %v", result, err)
					}
					read(dest, old)
				}
			}
			read(asset.FilePath, source)
		})
	}
}

func TestCompressionCopyNeverOverwritesChangedDestination(t *testing.T) {
	for _, existed := range []bool{false, true} {
		path, asset := lightboxExportFixture(t)
		dest := filepath.Join(path, "original.jpg")
		if existed {
			if err := os.WriteFile(dest, []byte("before"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		plans, err := PlanCompressionCopies(t.Context(), path, []LibraryRow{asset}, ".jpg")
		if err != nil {
			t.Fatal(err)
		}
		ids, err := compressInspectorCopy(t.Context(), path, asset, MediaTranscodeRequest{TargetExt: ".jpg"}, plans[0], CompressionReplace, nil,
			func(_ context.Context, _, target string, _ media.TranscodeOptions) error {
				if err := os.WriteFile(dest, []byte("changed"), 0600); err != nil {
					return err
				}
				return os.WriteFile(target, []byte("new"), 0600)
			})
		if err == nil || len(ids) != 0 {
			t.Fatalf("destination change accepted: %v, %v", ids, err)
		}
		if got, err := os.ReadFile(dest); err != nil || string(got) != "changed" {
			t.Fatalf("destination overwritten: %q, %v", got, err)
		}
		if _, err := os.Stat(filepath.Join(path, "original (1).jpg")); !os.IsNotExist(err) {
			t.Fatalf("destination change unexpectedly renamed the output: %v", err)
		}
	}
}

func TestCompressionCopyPlanProtectsAllSelectedOriginals(t *testing.T) {
	path, asset := lightboxExportFixture(t)
	other := asset
	other.FilePath = filepath.Join(path, "original (1).png")
	plans, err := PlanCompressionCopies(t.Context(), path, []LibraryRow{asset, other}, ".png")
	if err != nil || len(plans) != 2 {
		t.Fatalf("plans = %+v, %v", plans, err)
	}
	for _, plan := range plans {
		target := filepath.Join(path, plan.Name)
		if target == asset.FilePath || target == other.FilePath {
			t.Fatalf("plan can overwrite a selected original: %+v", plans)
		}
	}
	if plans[0].Name == plans[1].Name {
		t.Fatalf("two jobs have the same destination: %+v", plans)
	}
}

func TestParseCompressionCopyActionIgnoresLegacySkip(t *testing.T) {
	if got := ParseCompressionCopyAction(string(CompressionSkip)); got != CompressionAsk {
		t.Fatalf("saved Skip resolved to %q; want Ask", got)
	}
}
