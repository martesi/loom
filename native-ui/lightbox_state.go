package nativeui

import (
	"cmp"
	"image"
	"log"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

type lightboxPosition struct {
	deck []int64
	id   int64
}

func (pos lightboxPosition) neighbor(step int) int64 {
	index := slices.Index(pos.deck, pos.id)
	if index < 0 || len(pos.deck) < 2 {
		return 0
	}
	return pos.deck[(index+step+len(pos.deck))%len(pos.deck)]
}

type lightboxNeighbor struct {
	bitmap        *ui.Bitmap
	width, height int
}

type lightboxPreviewSource struct {
	path        string
	revision    int64
	fingerprint string
}

func previewSourceForSlide(asset service.LibraryRow) lightboxPreviewSource {
	return lightboxPreviewSource{asset.FilePath, asset.SourceRevision, asset.SourceFingerprint}
}

type lightboxState struct {
	fileCheck             *lightboxFileCheck
	infoTab               int
	canvasDock            canvasDockState
	stage                 ui.Element
	projection            *lightboxProjection
	repository            *WorkspaceData
	folder                *assetFolderView
	position              lightboxPosition
	back                  []int64
	forward               []int64
	bitmap                *ui.Bitmap
	animation             lightboxAnimation
	neighbors             [2]lightboxNeighbor // Display only. Never a selected preview or export source.
	thumbnailOnly         bool
	viewOnly              bool
	originalReason        string
	originalReasonRequest uint64
	copySource            image.Image // Immutable pixels of the accepted slide.
	copyStatus            string
	status                string
	relatedPosterRevision uint64
	relatedPosterBitmaps  map[canvasPosterKey]*ui.Bitmap
	info                  bool
	camera                lightboxCamera
	swipe                 lightboxSwipe
	export                *lightboxExport
	exportStatus          string
}

func (d *Desktop) lightboxOpenActionOnUI() func(int64) {
	if d.closed || d.loading || d.cacheInvalidating || d.workspace == nil || d.dispatcher == nil || d.assetLifecycleCommandID != 0 || d.trashConfirmation != nil {
		return nil
	}
	workspace, page, version := d.workspace, d.page, d.assetStatusVersion
	folder := d.assetFolder
	return func(id int64) {
		if d.closed || d.loading || d.workspace != workspace || d.page != page || d.assetStatusVersion != version ||
			page == assetsPage && d.assetFolder != folder {
			return
		}
		d.openLightboxOnUI(id)
	}
}

func (d *Desktop) openLightboxOnUI(id int64) bool {
	return d.openLightboxFromAssetsOnUI(id, d.page == assetsPage)
}

func (d *Desktop) openLightboxFromAssetsOnUI(id int64, fromAssets bool) bool {
	if d.closed || d.loading || d.cacheInvalidating || d.workspace == nil || d.dispatcher == nil || d.lightbox != nil ||
		d.assetLifecycleCommandID != 0 || d.trashConfirmation != nil {
		return false
	}
	s := &lightboxState{repository: d.workspace, info: d.lightboxInfoOpen, canvasDock: d.canvasDockStateOnUI()}
	if fromAssets {
		s.folder = d.assetFolder
	}
	asset, ok := s.asset(id)
	if !ok {
		return false
	}
	deck := canvasLightboxDeck(d.workspace, id)
	if fromAssets {
		if s.folder == nil {
			deck = d.folderLightboxDeck(asset)
		} else {
			deck = s.folder.deck
		}
	}
	if !slices.Contains(deck, id) {
		return false
	}
	if d.lightboxPreview == nil {
		d.lightboxPreview = newDesktopPreviewWithPresentation(d, d.applyLightboxPreviewOnUI, false)
	}
	d.canvasPointer = canvasPointerGesture{}
	d.lightbox = s
	d.requestCanvasPosterPromotionOnUI(canvasPosterProjection{})
	if d.preview != nil {
		d.deferUIEffect(d.preview.pauseCanvasPosters(true))
		d.deferUIEffect(d.preview.setSelectionForSnapshot(d.selectedID, d.selectedAssetIsVideo(), false, d.assetStatusVersion))
	}
	d.deferUIEffect(d.lightboxPreview.setRepository(d.workspace.Repository.Path))
	d.showLightboxPositionOnUI(lightboxPosition{deck, id})
	return true
}

func (s *lightboxState) asset(id int64) (service.LibraryRow, bool) {
	if s.folder != nil {
		for _, asset := range s.folder.rows {
			if asset.ID == id {
				return asset, true
			}
		}
	}
	return lightboxAsset(s.repository, id)
}

func lightboxAsset(workspace *WorkspaceData, id int64) (service.LibraryRow, bool) {
	if asset, ok := workspace.relations.active[id]; ok && !asset.Trashed {
		return asset, true
	}
	for _, assets := range [][]service.LibraryRow{workspace.Assets, workspace.ArchivedAssets} {
		for _, asset := range assets {
			if asset.ID == id && !asset.Trashed {
				return asset, true
			}
		}
	}
	return service.LibraryRow{}, false
}

func canvasLightboxDeck(workspace *WorkspaceData, id int64) []int64 {
	seen := map[int64]bool{id: true}
	queue := []int64{id}
	for len(queue) > 0 {
		node := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, relation := range workspace.relations.sources[node] {
			next := relation.SourceImageID
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
		for _, relation := range workspace.relations.derived[node] {
			next := relation.DerivedImageID
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	if workspace.Canvas == nil {
		return []int64{id}
	}
	deck := make([]int64, 0, len(seen))
	for _, asset := range workspace.Canvas.Images {
		if seen[asset.ID] && !asset.Trashed {
			deck = append(deck, asset.ID)
		}
	}
	if len(deck) > 1 && (workspace.Mode == string(workspaceToolbarView) || workspace.Mode == string(workspaceToolbarEdit)) {
		sortLightboxByGraphOrder(workspace.Canvas, deck)
	}
	return deck
}

// Match the Wails connected-component carousel's projection order. Only its
// own component is needed; placement of unrelated components does not affect it.
func sortLightboxByGraphOrder(canvas *service.CanvasData, deck []int64) {
	inDeck := make(map[int64]bool, len(deck))
	for _, id := range deck {
		inDeck[id] = true
	}
	input := chronolayout.Input{}
	for _, image := range canvas.Images {
		if inDeck[image.ID] {
			w, h := displayedCanvasSize(image)
			input.Nodes = append(input.Nodes, chronolayout.Node{ID: strconv.FormatInt(image.ID, 10), Width: w, Height: h})
		}
	}
	for _, relation := range canvas.Relationships {
		if inDeck[relation.SourceImageID] && inDeck[relation.DerivedImageID] {
			input.Edges = append(input.Edges, chronolayout.Edge{
				ID: strconv.FormatInt(relation.ID, 10), Source: strconv.FormatInt(relation.SourceImageID, 10),
				Target: strconv.FormatInt(relation.DerivedImageID, 10), PairingOrder: float64(relation.PairingOrder),
			})
		}
	}
	rank := make(map[int64]int, len(deck))
	if projection, err := chronolayout.LayoutChronologicalGraph(input); err == nil {
		for _, component := range projection.Components {
			for _, box := range component.Boxes {
				id, _ := strconv.ParseInt(box.ID, 10, 64)
				rank[id] = len(rank)
			}
		}
	}
	slices.SortFunc(deck, func(a, b int64) int {
		left, foundLeft := rank[a]
		right, foundRight := rank[b]
		if foundLeft != foundRight {
			if foundLeft {
				return -1
			}
			return 1
		}
		if foundLeft {
			return cmp.Compare(left, right)
		}
		return cmp.Compare(a, b)
	})
}

func (d *Desktop) folderLightboxDeck(origin service.LibraryRow) []int64 {
	folder := filepath.Dir(origin.FilePath)
	assets := d.workspace.assetSnapshot(d.assetStatus)
	catalog, key := d.currentAssetTagCatalog(), d.currentAssetTagKey()
	deck := make([]int64, 0)
	for position := range assets {
		i := position
		if len(d.assetOrder) == len(assets) && d.assetOrderStatus == d.assetStatus {
			i = d.assetOrder[position]
		}
		asset := assets[i]
		if !asset.Trashed && filepath.Dir(asset.FilePath) == folder && d.pairingFilter.matches(asset) &&
			d.availabilityFilter.matches(asset) && catalog.matches(asset, key) {
			deck = append(deck, asset.ID)
		}
	}
	return deck
}

func (d *Desktop) showLightboxPositionOnUI(pos lightboxPosition) {
	s := d.lightbox
	asset, ok := s.asset(pos.id)
	if !ok {
		return
	}
	if pos.id != s.position.id {
		s.stopFileCheck()
		d.cancelLightboxExportOnUI(s)
		d.clearLightboxPostersOnUI(s)
	}
	s.position = pos
	s.camera = lightboxCamera{zoom: 1, sourceW: asset.Width, sourceH: asset.Height}
	s.swipe.resetUnfinished()
	s.bitmap = nil
	s.showAnimation(nil)
	s.neighbors = [2]lightboxNeighbor{}
	s.thumbnailOnly, s.viewOnly = false, false
	s.originalReason = ""
	s.copySource = nil
	s.copyStatus = ""
	s.status = "Loading preview…"
	d.deferUIEffect(d.lightboxPreview.setSelectionForSource(pos.id, store.IsVideoFile(asset.FilePath), true, d.assetStatusVersion, previewSourceForSlide(asset)))
}

func (d *Desktop) stepLightboxOnUI(step int) {
	s := d.lightbox
	id := s.position.neighbor(step)
	if id == 0 {
		return
	}
	s.forward = nil
	d.showLightboxPositionOnUI(lightboxPosition{s.position.deck, id})
}

func (d *Desktop) jumpLightboxOnUI(id int64) {
	s := d.lightbox
	if id == s.position.id {
		return
	}
	if _, ok := lightboxAsset(s.repository, id); !ok {
		return
	}
	s.back = append(s.back, s.position.id)
	s.forward = nil
	d.showLightboxPositionOnUI(s.positionForJump(id))
}

func (s *lightboxState) positionForJump(id int64) lightboxPosition {
	deck := s.position.deck
	if !slices.Contains(deck, id) {
		deck = canvasLightboxDeck(s.repository, id)
		if !slices.Contains(deck, id) {
			deck = []int64{id}
		}
	}
	return lightboxPosition{deck, id}
}

func (d *Desktop) lightboxHistoryOnUI(back bool) {
	s := d.lightbox
	from, to := &s.forward, &s.back
	if back {
		from, to = &s.back, &s.forward
	}
	if len(*from) == 0 {
		return
	}
	id := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	*to = append(*to, s.position.id)
	d.showLightboxPositionOnUI(s.positionForJump(id))
}

func (d *Desktop) dismissLightboxOnUI() {
	if d.lightbox == nil {
		return
	}
	d.lightbox.stopFileCheck()
	d.cancelLightboxExportOnUI(d.lightbox)
	d.clearLightboxPostersOnUI(d.lightbox)
	d.lightbox = nil
	d.deferUIEffect(d.lightboxPreview.setRepository(""))
	if d.preview != nil {
		if d.page == assetsPage && !d.closed && !d.loading {
			d.deferUIEffect(d.preview.setSelectionForSnapshot(d.selectedID, d.selectedAssetIsVideo(), true, d.assetStatusVersion))
		}
		d.deferUIEffect(d.preview.pauseCanvasPosters(false))
	}
}

func (d *Desktop) applyLightboxPreviewOnUI(identity previewIdentity, result service.PreviewResult, _ error, state previewViewKind) {
	s := d.lightbox
	if d.closed || s == nil || d.workspace != s.repository || identity.imageID != s.position.id ||
		identity.assetStatusVersion != d.assetStatusVersion || !d.lightboxPreview.matches(identity) {
		return
	}
	asset, ok := s.asset(s.position.id)
	if !ok || previewSourceForSlide(asset) != identity.lightboxSource {
		return
	}
	if result.OriginalReason != "" {
		s.originalReason = lightboxOriginalReasonText(result.OriginalReason)
		if s.originalReasonRequest != identity.requestID {
			s.originalReasonRequest = identity.requestID
			log.Printf("loom Lightbox: original detail unavailable (%s; request=%d)", result.OriginalReason, identity.requestID)
		}
	} else {
		s.originalReason = ""
	}
	switch {
	case state == previewViewReady && result.Image != nil:
		s.bitmap = ui.NewBitmap(result.Image)
		s.showAnimation(result.Animation)
		s.thumbnailOnly = result.ThumbnailOnly
		s.viewOnly = result.ThumbnailOnly || result.ViewOnly
		if s.viewOnly {
			s.copySource = nil
			s.stopFileCheck()
			d.cancelLightboxExportOnUI(s)
		} else {
			s.copySource = result.Image
		}
		d.lightboxPreview.queueLightboxNeighbors(s, identity)
		if s.camera.sourceW <= 0 || s.camera.sourceH <= 0 {
			s.camera.sourceW, s.camera.sourceH = s.bitmap.Size()
		}
		s.status = ""
	case state == previewViewMiss:
		s.status = "No preview is available."
	case state == previewViewUnsupported:
		s.status = "Cached previews are unavailable on this platform."
	case state == previewViewBusy:
		s.status = "Preview is busy. Close and reopen to retry."
	default:
		s.status = "The preview could not be read."
	}
}

func lightboxOriginalReasonText(reason service.LightboxOriginalReason) string {
	switch reason {
	case service.LightboxOriginalUnverified:
		return "Could not verify the original file."
	case service.LightboxOriginalStale:
		return "The original changed. Rescan the repository."
	case service.LightboxOriginalSize:
		return "The original exceeds the preview size limit."
	case service.LightboxOriginalCodec:
		return "The original encoding or dimensions are unsupported."
	case service.LightboxOriginalLink:
		return "This linked original is outside approved preview access."
	default:
		return ""
	}
}
