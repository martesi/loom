package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

type assetGalleryOptions struct {
	size    int // -1 compact, 0 standard, 1 large
	contain bool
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

func renderGalleryOptions(c *ui.Context, actions workspaceActions, theme *ui.Theme) {
	if actions.SetGalleryOptions == nil {
		return
	}
	options := actions.GalleryOptions
	ui.Column(c).MinWidth(0).Gap(theme.Space(1)).Children(func() {
		sizes := []string{"Small", "Standard", "Large"}
		size := sizes[options.size+1]
		control := ui.Select(c, &size, sizes).Label("Gallery card size")
		if control.Changed() {
			if index := slices.Index(sizes, size); index >= 0 {
				options.size = index - 1
				actions.SetGalleryOptions(options)
			}
		}
		fit := "Cover"
		if options.contain {
			fit = "Contain"
		}
		control = ui.Select(c, &fit, []string{"Cover", "Contain"}).Label("Gallery image fit")
		if control.Changed() {
			options.contain = fit == "Contain"
			actions.SetGalleryOptions(options)
		}
	})
}
