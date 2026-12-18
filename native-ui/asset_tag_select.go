package nativeui

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const assetTagPageSize = 24

func renderAssetTagSelect(actions workspaceActions) {
	catalog := actions.TagFilterCatalog
	value := catalog.labelForKey(actions.TagFilterKey)
	chosen := ui.NewSignal(value)
	bind := func(labels []string) {
		ui.Select(chosen, labels).Label("Asset tags").HasPopup(ui.PopupListBox).Style(s.Width(s.Fill)).OnChange(func() {
			if key, ok := catalog.keyForLabel(chosen.Get()); ok {
				actions.SetTagFilter(key)
			}
		})
	}
	if len(catalog.options) <= assetTagPageSize {
		labels := catalog.labels
		if actions.TagFilterKey == savedAssetTagKey {
			labels = append(slices.Clone(labels), value)
		}
		bind(labels)
		return
	}
	page := ui.NewSignal(max(0, (actions.TagFilterKey-1)/assetTagPageSize))
	ui.Dynamic(func() {
		first := page.Get() * assetTagPageSize
		last := min(first+assetTagPageSize, len(catalog.options))
		labels := append([]string{allAssetTagsLabel}, catalog.labels[first+1:last+1]...)
		if !slices.Contains(labels, value) {
			labels = append(labels, value)
		}
		bind(labels)
		ui.Row().Style(s.Gap(6)).Children(func() {
			ui.Button("Previous tags").Disabled(first == 0).OnClick(func() { page.Set(page.Peek() - 1) })
			ui.Textf("%d–%d of %d", first+1, last, len(catalog.options))
			ui.Button("Next tags").Disabled(last == len(catalog.options)).OnClick(func() { page.Set(page.Peek() + 1) })
		})
	})
}
