//go:build linux || windows

package service

import (
	"context"
	"errors"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestPickerCopySourceProofPairAndRetiredSingleLink(t *testing.T) {
	repoPath, id, active, anchor := ownedPickerCopyFixture(t)
	verify := func() string {
		t.Helper()
		s, err := OpenPreviewSession(repoPath)
		if err != nil {
			t.Fatal(err)
		}
		defer s.CloseError()
		wantInfo, err := os.Stat(active)
		if err != nil {
			t.Fatal(err)
		}
		want := previewRevision(active, wantInfo.Size(), wantInfo.ModTime(), 1)
		got, err := s.inner.verifyPickerCopySource(t.Context(), id)
		if err != nil || got != want {
			t.Fatalf("active Picker Copy did not prove revision %q: %q / %v", want, got, err)
		}
		return got
	}
	// The existing unlinked PNG opener must still reject ordinary two-link
	// Copy files; the special proof must not relax this generic boundary.
	s, err := OpenPreviewSession(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	file, err := openRenditionSource(s.inner.root, filepath.Base(active))
	if file != nil {
		_ = file.Close()
	}
	if closeErr := s.CloseError(); err == nil || closeErr != nil {
		t.Fatalf("generic unlinked PNG opener accepted the pair: %v, close=%v", err, closeErr)
	}
	before := verify()
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestImportSessionBoundaryChild$")
	child.Env = append(os.Environ(), "LOOM_IMPORT_SESSION_REPO="+repoPath)
	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("retire prior import history: %v\n%s", err, output)
	}
	expectAbsentImport(t, anchor)
	if after := verify(); before != after {
		t.Fatal("retiring the private anchor changed the revision of the active Copy")
	}
}

func TestPickerCopySourceProofRejectsUnverifiedNamesAndState(t *testing.T) {
	for _, scenario := range []string{"no durable marker", "different owned filename", "unexpected extra link", "stale contents", "undone", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			repoPath, id, active, anchor := ownedPickerCopyFixture(t)
			repo, err := store.Bootstrap(repoPath)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = repo.Close() })
			ctx := t.Context()
			switch scenario {
			case "no durable marker":
				_, err = repo.DB.Exec(`UPDATE import_file_ownership SET picker_copy = 0 WHERE image_id = ?`, id)
			case "different owned filename":
				// Use an ordinary, differently owned pair with the right path shape.
				// Keep the original private link so the active Copy still has two names.
				if err = os.Rename(anchor, anchor+".saved"); err == nil {
					err = os.WriteFile(anchor, []byte("different"), 0o600)
				}
				if err == nil {
					err = os.Link(anchor, anchor+".other-link")
				}
			case "unexpected extra link":
				err = os.Link(active, filepath.Join(repoPath, "Third name.png"))
			case "stale contents":
				err = os.WriteFile(active, []byte("edited copy"), 0o600)
			case "undone":
				assertImportHistory(t, repoPath, false)
			case "canceled":
				canceled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = canceled
			}
			if err != nil {
				t.Fatal(err)
			}
			s, err := OpenPreviewSession(repoPath)
			if err != nil {
				t.Fatal(err)
			}
			defer s.CloseError()
			got, err := s.inner.verifyPickerCopySource(ctx, id)
			if got != "" || err == nil || (scenario == "canceled" && !errors.Is(err, context.Canceled)) {
				t.Fatalf("unexpected source proof: %q / %v", got, err)
			}
		})
	}
}

func ownedPickerCopyFixture(t *testing.T) (repoPath string, id int64, path, anchor string) {
	t.Helper()
	source := filepath.Join(t.TempDir(), "Picked.png")
	if err := os.WriteFile(source, scannedPNGPixel(t, color.RGBA{G: 240, A: 255}), 0o600); err != nil {
		t.Fatal(err)
	}
	return importOwnedPickerCopyFixture(t, source)
}

func importOwnedPickerCopyFixture(t *testing.T, source string) (repoPath string, id int64, path, anchor string) {
	t.Helper()
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	ids, err := ImportPickedMedia(repo.Path, []string{source})
	if err != nil || len(ids) != 1 {
		t.Fatalf("import real Picker Copy fixture: %v / %v", ids, err)
	}
	err = repo.DB.QueryRow(`SELECT i.file_path, o.anchor_path FROM images i
		JOIN import_file_ownership o ON i.id = o.image_id WHERE i.id = ?`, ids[0]).Scan(&path, &anchor)
	if err != nil {
		t.Fatal(err)
	}
	activeInfo, err := os.Stat(path)
	anchorInfo, anchorErr := os.Stat(anchor)
	if err != nil || anchorErr != nil || !os.SameFile(activeInfo, anchorInfo) {
		t.Fatalf("proof fixture requires the real owned hard-link pair: %v / %v", err, anchorErr)
	}
	return repo.Path, ids[0], path, anchor
}
