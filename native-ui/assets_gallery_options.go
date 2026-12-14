package nativeui

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type galleryControls struct {
	show, captions *ui.Signal[bool]
}

type assetGalleryOptions struct {
	size           int // -1 compact, 0 standard, 1 large
	contain        bool
	hideFilename   bool
	hideDimensions bool
	showTags       bool
	showPrompt     bool
}

func (options assetGalleryOptions) dimensions() (width, height, imageHeight float32) {
	switch options.size {
	case -1:
		return 112, 132, 64
	case 1:
		return 208, 208, 140
	default:
		return 148, 164, 96
	}
}

func (d *Desktop) changeGallerySizeOnUI(delta int) {
	d.galleryOptions.size = max(-1, min(1, d.galleryOptions.size+delta))
}

func renderGalleryOptions(actions workspaceActions, theme *ui.Theme, captionsOpen *ui.Signal[bool]) {
	if actions.SetGalleryOptions == nil {
		return
	}
	options := actions.GalleryOptions
	save := func() { actions.SetGalleryOptions(options) }
	ui.Column().Style(s.MinWidth(0), s.Gap(theme.Space(1))).Children(func() {
		sizes := []string{"Small", "Standard", "Large"}
		size := ui.NewSignal(sizes[options.size+1])
		ui.Select(size, sizes).Label("Gallery card size").OnChange(func() {
			if index := slices.Index(sizes, size.Get()); index >= 0 {
				options.size = index - 1
				save()
			}
		})
		fitLabel := "Cover"
		if options.contain {
			fitLabel = "Contain"
		}
		fit := ui.NewSignal(fitLabel)
		ui.Select(fit, []string{"Cover", "Contain"}).Label("Gallery image fit").OnChange(func() {
			options.contain = fit.Get() == "Contain"
			save()
		})
		ui.Button("Card captions").Expanded(captionsOpen).OnClick(func() {
			captionsOpen.Set(!captionsOpen.Get())
		})
		ui.Show(captionsOpen, func() {
			filename := ui.NewSignal(!options.hideFilename)
			ui.Checkbox(filename, "Show filename").OnChange(func() {
				options.hideFilename = !filename.Get()
				save()
			})
			dimensions := ui.NewSignal(!options.hideDimensions)
			ui.Checkbox(dimensions, "Show dimensions").OnChange(func() {
				options.hideDimensions = !dimensions.Get()
				save()
			})
			tags := ui.NewSignal(options.showTags)
			ui.Checkbox(tags, "Show tags").OnChange(func() {
				options.showTags = tags.Get()
				save()
			})
			if extendedWorkspace {
				prompt := ui.NewSignal(options.showPrompt)
				ui.Checkbox(prompt, "Show prompt").OnChange(func() {
					options.showPrompt = prompt.Get()
					save()
				})
			}

		})
	})
}
