package main

func (b *board) clearConnectTool() {
	b.connectTool = ""
	b.connectAnchor = -1
}

func (b *board) connectAnchorSelected() bool {
	return b.connectAnchor >= 0 && len(b.selected) == 1 && b.selected[b.connectAnchor]
}

func (b *board) reconcileConnectTool() {
	if b.connectTool != "" && !b.connectAnchorSelected() {
		b.clearConnectTool()
	}
}
