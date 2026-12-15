//go:build linux || windows

package service

import (
	"encoding/base64"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"loom/internal/store"
)

func TestPickedLinkOriginalIsLocalApprovalAndTracksInPlaceEdits(t *testing.T) {
	for _, hard := range []bool{false, true} {
		name := "symlink"
		if hard {
			name = "hardlink"
		}
		t.Run(name, func(t *testing.T) {
			configs := t.TempDir()
			isolatePickedLinkConfig(t, configs)
			sandbox := t.TempDir()
			source := filepath.Join(sandbox, "original.jpg")
			original := color.RGBA{R: 220, A: 255}
			updated := color.RGBA{B: 220, A: 255}
			writeContainedLinkImage(t, source, ".jpg", original)
			input, err := filepath.EvalSymlinks(source)
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(sandbox, "repo")
			repo, err := store.Bootstrap(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer repo.Close()
			if err := (&SettingsService{}).Set(repo.Path, importModeSetting, importLink); err != nil {
				t.Fatal(err)
			}
			var ids []int64
			if hard {
				bytes, identity, err := readNativeImportSource(input, maxClipboardItemBytes)
				if err != nil {
					t.Fatal(err)
				}
				media := []ClipboardMedia{{Name: filepath.Base(input), Data: base64.StdEncoding.EncodeToString(bytes)}}
				unsupportedSymlink := func(string, string) error { return syscall.EPERM }
				ids, err = importPreparedBatch(repo.Path, media, []nativeImportSource{{path: input, identity: identity}},
					importLink, false, 0, 0, importLinkPicker, unsupportedSymlink, os.Link)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				probe := filepath.Join(sandbox, "probe.jpg")
				if err := os.Symlink(input, probe); err != nil {
					t.Skipf("native symbolic links unavailable: %v", err)
				}
				if err := os.Remove(probe); err != nil {
					t.Fatal(err)
				}
				ids, err = ImportPickedMedia(repo.Path, []string{input})
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(ids) != 1 {
				t.Fatalf("Link import returned %v", ids)
			}
			approval, err := loadPickedLink(repo.Path, ids[0])
			if err != nil {
				t.Fatalf("expected durable locally approved Link on test filesystem: %v", err)
			}
			if hard != (approval.Anchor != "") {
				t.Fatal("wrong link mode in approval")
			}
			scan := func() store.Image {
				t.Helper()
				if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
					t.Fatal(err)
				}
				row, err := repo.GetImageByID(ids[0])
				if err != nil {
					t.Fatal(err)
				}
				return row
			}
			lookup := func(row store.Image) PreviewResult {
				t.Helper()
				s, err := OpenPreviewSession(repo.Path)
				if err != nil {
					t.Fatal(err)
				}
				defer s.CloseError()
				got, _ := s.LookupLightboxRendition(t.Context(), PreviewRequest{ImageID: row.ID, Tier: 640},
					row.FilePath, row.SourceRevision, row.SourceFingerprint)
				return got
			}
			assertOriginal := func(row store.Image, fill color.RGBA) {
				t.Helper()
				got := lookup(row)
				if got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds() != image.Rect(0, 0, 1000, 750) ||
					got.ThumbnailOnly || !got.ViewOnly || got.OriginalReason != "" {
					t.Fatalf("expected original for explicit Link: %+v", got)
				}
				pixel := color.NRGBAModel.Convert(got.Image.At(500, 375)).(color.NRGBA)
				if pixel.R < fill.R/2 || pixel.B < fill.B/2 || fill.R == 0 && pixel.R > 50 || fill.B == 0 && pixel.B > 50 {
					t.Fatalf("wrong original color: %v", pixel)
				}
			}
			row := scan()
			assertOriginal(row, original)

			// The repo journal and digests are identical, but another local
			// app profile has not approved this source.
			isolatePickedLinkConfig(t, t.TempDir())
			if got := lookup(row); got.Image != nil {
				t.Fatal("repository import metadata granted external original access")
			}
			isolatePickedLinkConfig(t, configs)
			before, err := os.Stat(source)
			if err != nil {
				t.Fatal(err)
			}
			writeContainedLinkImage(t, source, ".jpg", updated)
			if err := os.Chtimes(source, time.Now(), before.ModTime().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			if got := lookup(row); got.Image != nil {
				t.Fatal("changed bytes appeared with the stale displayed revision")
			}
			row = scan()
			assertOriginal(row, updated)

			replacement := filepath.Join(sandbox, "replacement.jpg")
			writeContainedLinkImage(t, replacement, ".jpg", updated)
			if !hard {
				if err := os.Remove(row.FilePath); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(replacement, row.FilePath); err != nil {
					t.Fatal(err)
				}
				if got := lookup(scan()); got.Image != nil || got.OriginalReason != LightboxOriginalLink {
					t.Fatalf("approval followed a retargeted symlink: %+v", got)
				}
				if err := os.Remove(row.FilePath); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(source, row.FilePath); err != nil {
					t.Fatal(err)
				}
				assertOriginal(scan(), updated)
			}
			if hard {
				if err := os.Remove(row.FilePath); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(replacement, row.FilePath); err != nil {
					t.Fatal(err)
				}
			} else {
				// Same absolute name, same pixels, different file identity.
				if err := os.Remove(source); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(replacement, source); err != nil {
					t.Fatal(err)
				}
			}
			row = scan()
			if got := lookup(row); got.Image != nil || got.OriginalReason != LightboxOriginalLink {
				t.Fatalf("the old approval allowed a replacement: %+v", got)
			}
		})
	}
}

func isolatePickedLinkConfig(t *testing.T, path string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", path)
	t.Setenv("APPDATA", path)
}
