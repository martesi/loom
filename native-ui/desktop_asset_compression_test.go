package nativeui

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"

	"loom/internal/service"
)

func TestNativeAssetCompressionReportsLayoutRefreshFailure(t *testing.T) {
	if !service.LightboxExportSupported() {
		t.Skip("confined compression requires Linux or Windows")
	}
	path, images := seedAssetSortAssets(t)
	d, dispatcher, tester := openArchivedAssetBrowser(t, path)
	tester.Resize(1250, 1040)
	tester.Frame()
	openCatalogDrawer(t, tester)
	label := assetListItemLabel(images["newest.png"].ID, "newest.png")
	clickDrawerPaletteControl(t, tester, label)
	if err := tester.RightClick(label); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("Compress…"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetCompression != nil && d.assetCompression.loading }, nil, "compression preferences")
	catalog, err := readAssetLifecycleCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	oldLog := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(oldLog) })
	// The copy is committed and the Assets catalog reload succeeds, but the
	// Canvas layout could not be refreshed. Inject the worker's completion.
	cause := errors.New("refresh canvas placement: injected read failure")
	d.runOnUI(func() {
		const id = 101
		d.assetCompression.commandID = id
		d.applyAssetLifecycleOutcomeOnUI(currentCommandOutcome{
			ID: id, TargetPath: path, Outcome: commandOutcome{Status: commandFailed, Err: cause,
				Rescan: &desktopRescanPayload{
					lifecycle:        &assetLifecycleRequest{source: d.workspace, action: compressAssetMenuAction},
					lifecycleCatalog: catalog,
					assetCompression: &assetCompressionOutcome{compressed: 1, refreshFailed: true},
					err:              cause,
				}},
		})
	})
	tester.Frame()
	const want = "1 compressed. Workspace refresh failed. Rescan the repository before retrying."
	assertUnifiedActionFailure(t, d, tester, compressionFailureTitle, want)
	if d.assetCompression.notice != "" {
		t.Fatalf("compression duplicated terminal failure inside the dialog: %q", d.assetCompression.notice)
	}
	if !strings.Contains(logs.String(), cause.Error()) {
		t.Fatalf("compression log omitted the cause: %s", logs.String())
	}
}

func TestNativeAssetMenuCompressesBatchWithExistingPreferences(t *testing.T) {
	if !service.LightboxExportSupported() {
		t.Skip("confined compression requires Linux or Windows")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg is required")
	}
	for _, scenario := range []struct {
		name, mode string
		editSource bool
	}{
		{name: "copy", mode: "copy"},
		{name: "replace", mode: "replace"},
		{name: "changed source", mode: "copy", editSource: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			path, images := seedAssetSortAssets(t)
			settings := &service.SettingsService{}
			for key, value := range map[string]string{
				"mode": scenario.mode, "format": "webp", "quality": "70", "max_width": "16", "max_height": "",
			} {
				if err := settings.Set(path, assetCompressionSettingsPrefix+key, value); err != nil {
					t.Fatal(err)
				}
			}
			d, dispatcher, tester := openArchivedAssetBrowser(t, path)
			tester.Resize(float32(1250), float32(1040))
			tester.Frame()
			openCatalogDrawer(t, tester)
			a, b := "newest.png", "tie-a.png"
			clickDrawerPaletteControl(t, tester, assetListItemLabel(images[a].ID, a))
			bLabel := assetListItemLabel(images[b].ID, b)
			if err := testerClickWith(tester, ui.Cmd, bLabel); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if err := tester.RightClick(bLabel); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if err := tester.Click("Compress…"); err != nil {
				t.Fatalf("open compression: %v; %q", err, tester.Texts())
			}
			tester.Frame()
			awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetCompression != nil && d.assetCompression.loading }, nil, "compression preferences")
			tester.Frame()
			state := d.assetCompression
			if state == nil || state.options.format != "WebP" || state.options.quality != 70 ||
				state.options.width != 16 || state.options.replace() != (scenario.mode == "replace") ||
				!tester.HasText("2 assets selected") {
				t.Fatalf("wrong context selection or saved compression options: %+v; %q", state, tester.Texts())
			}
			tester.Resize(680, 480)
			tester.Frame()
			if dialog, ok := tester.AccessByRole(ui.RoleDialog, "Compress images"); !ok || dialog.Bounds.H > 448 {
				t.Fatalf("compression dialog did not fit the resized window: %+v", dialog.Bounds)
			}
			for _, at := range tester.Untracked() {
				if strings.Contains(at, "desktop_asset_compression.go:") {
					t.Errorf("compression read a one-time signal outside a binding at %s", at)
				}
			}
			tester.Resize(1250, 1040)
			tester.Frame()
			if scenario.editSource {
				writePNG(t, images[a].FilePath, color.RGBA{R: 211, G: 155, B: 46, A: 255})
			}
			operation := "Compress"
			if scenario.mode == "replace" {
				operation = "Replace originals"
			}
			if err := tester.Click(operation); err != nil {
				t.Fatalf("start compression: %v; %q", err, tester.Texts())
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if d.assetCompression != state || state.commandID == 0 && !state.loading {
				t.Fatal("Escape dismissed the in-flight compression")
			}
			timer := time.NewTimer(20 * time.Second)
			defer timer.Stop()
			for state.loading || state.commandID != 0 {
				select {
				case update := <-dispatcher.updates:
					update()
					tester.Frame()
				case <-timer.C:
					t.Fatal("batch compression did not finish")
				}
			}
			if d.selectedID != 0 || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{images[a].ID, images[b].ID}) ||
				d.canvasDrawers.assetsAnchor != images[b].ID {
				t.Fatalf("context compression moved the drawer selection or anchor: canvas=%d assets=%v anchor=%d",
					d.selectedID, d.canvasDrawers.assetsSelection, d.canvasDrawers.assetsAnchor)
			}
			if scenario.editSource {
				assertUnifiedActionFailure(t, d, tester, compressionFailureTitle,
					"1 compressed, 1 failed. Check FFmpeg, the original files, and available space.")
				if state.notice != "" {
					t.Fatalf("partial compression failure leaked into legacy feedback: %q", state.notice)
				}
			} else if state.notice != "2 compressed" || !tester.HasText(state.notice) {
				t.Fatalf("compression summary = %q, want two successful compressions", state.notice)
			}
			for _, name := range []string{a, b} {
				old := images[name]
				row := rowForName(d.workspace.Assets, strings.TrimSuffix(name, ".png")+".webp")
				if scenario.editSource && name == a {
					if row.ID != 0 {
						t.Fatal("the externally changed original produced a copy")
					}
					continue
				}
				if row.ID == 0 || (row.ID == old.ID) != (scenario.mode == "replace") {
					t.Fatalf("wrong compression output identity: %+v", row)
				}
				file, err := os.Open(row.FilePath)
				if err != nil {
					t.Fatal(err)
				}
				pixels, format, err := image.Decode(file)
				_ = file.Close()
				if err != nil || format != "webp" || pixels.Bounds().Size() != image.Pt(16, 12) {
					t.Fatalf("output is not a 16 by 12 WebP: format=%q err=%v", format, err)
				}
				if scenario.mode == "copy" {
					if _, err := os.Stat(old.FilePath); err != nil {
						t.Fatalf("copy removed the original: %v", err)
					}
				}
			}
			if err := tester.Click("Close operation"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if scenario.mode == "replace" {
				bLabel = assetListItemLabel(images[b].ID, filepath.Base(strings.TrimSuffix(b, ".png")+".webp"))
			}
			if d.assetCompression != nil || !tester.Focused(bLabel) {
				t.Fatalf("close did not return focus to the invoking Assets row %q", bLabel)
			}
		})
	}
}
