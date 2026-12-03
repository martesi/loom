import { plural } from '@lingui/core/macro'
import { Trans } from '@lingui/react/macro'
import { type MutableRefObject, memo, useEffect, useRef, useState } from 'react'
import {
  ImageService,
  type LibraryRow,
  LibraryService,
  TagService,
} from '../../../bindings/loom/internal/service'
import type { CanvasAction } from '../../lib/action-catalog'
import { loadAssetSearch } from '../../lib/asset-search'
import {
  type AssetLayout,
  type AssetSort,
  type AssetView,
  DEFAULT_ASSET_VIEWS,
  matchesAssetView,
  sortAssetRows,
} from '../../lib/asset-views'
import { renditionGenerationUrl } from '../../lib/preview-tier'
import type { Selection } from '../../lib/selection'
import type {
  AssetActionTarget,
  RevealRequest,
} from '../../routes/canvas-actions-context'
import { Button } from '../ui/button'
import { AssetGallery } from './asset-gallery'
import { AssetList } from './asset-list'
import {
  type AssetContextMenuState,
  LibraryContextMenu,
} from './library-context-menu'
import { LibraryFilterControls } from './library-filter-controls'
import { useLibraryFileActions } from './use-library-file-actions'
import { useSavedAssetViews } from './use-saved-asset-views'

interface Props {
  path: string
  selection: Selection
  select: (ids: number[]) => void
  refresh: number
  renditionGeneration: number
  onError: (e: unknown) => void
  visible: (ids: number[]) => void
  reveal: RevealRequest | null
  change: () => Promise<void>
  preserveSelectionOnRefreshRef?: MutableRefObject<boolean>
  searchFocusRequest: number
  navigatorModeRequest: {
    mode: 'all' | 'folders'
    layout?: AssetLayout
    densityDelta?: -1 | 1
    request: number
  } | null
  itemActions: (target: AssetActionTarget) => CanvasAction[]
  onRunAction: (actionId: string, target: AssetActionTarget) => void
  // Opens the preview rooted at an asset row. `orderedIds` is the
  // ListDirectory file order captured alongside the current folder listing;
  // the route uses it to build the folder carousel.
  onPreview: (imageId: number, folder: string, orderedIds: number[]) => void
}
// Memoized: the Canvas route re-renders on every node-drag pointermove, but
// all props here are referentially stable across drag frames (stable
// callbacks from the route, unchanged selection/data), so the library list
// is skipped while dragging.
export const LibraryPanel = memo(function LibraryPanel({
  path,
  selection,
  select,
  refresh,
  renditionGeneration,
  onError,
  visible,
  reveal,
  change,
  preserveSelectionOnRefreshRef,
  searchFocusRequest,
  navigatorModeRequest,
  itemActions,
  onRunAction,
  onPreview,
}: Props) {
  const [mode, setMode] = useState('all'),
    [folder, setFolder] = useState(''),
    [search, setSearch] = useState(''),
    [status, setStatus] = useState(''),
    [pairing, setPairing] = useState(''),
    [tagId, setTagId] = useState(0),
    [filtersOpen, setFiltersOpen] = useState(false)
  const [layout, setLayout] = useState<AssetLayout>('list')
  const [sort, setSort] = useState<AssetSort>('recent')
  const [selectedViewId, setSelectedViewId] = useState('default-recent')
  const [galleryDensity, setGalleryDensity] = useState(1)
  const [imageFit, setImageFit] = useState<'cover' | 'contain'>('cover')
  const [overlays, setOverlays] = useState({
    filename: true,
    dimensions: true,
    tags: false,
    prompt: false,
  })
  const [rows, setRows] = useState<LibraryRow[]>([]),
    [dirs, setDirs] = useState<string[]>([]),
    [folderOrder, setFolderOrder] = useState<number[]>([]),
    [tags, setTags] = useState<{ id: number; name: string }[]>([])
  const [loading, setLoading] = useState(false)
  const [loadError, setLoadError] = useState(false)
  const [retryCount, setRetryCount] = useState(0)
  const [itemMenu, setItemMenu] = useState<AssetContextMenuState | null>(null)
  const searchInput = useRef<HTMLInputElement>(null)
  const currentRepoPathRef = useRef(path)
  const preserveSelectionAfterReveal = useRef(false)
  const loadStateRef = useRef({ mode, folder, search, status, pairing, tagId })
  loadStateRef.current = { mode, folder, search, status, pairing, tagId }
  if (currentRepoPathRef.current !== path) {
    currentRepoPathRef.current = path
    preserveSelectionAfterReveal.current = false
    if (itemMenu !== null) setItemMenu(null)
  }
  const callbacks = useRef({ onError, visible })
  callbacks.current = { onError, visible }
  const {
    savedViews,
    viewsLoaded,
    loadError: viewsLoadError,
    saveStatus,
    retryLoad,
    saveView,
    deleteView,
  } = useSavedAssetViews(path, onError)
  const views = [...DEFAULT_ASSET_VIEWS, ...savedViews]
  const savedViewIds = new Set(savedViews.map((view) => view.id))
  const currentView: AssetView = {
    id: selectedViewId,
    name: views.find((view) => view.id === selectedViewId)?.name ?? '',
    search,
    status: (status || 'all') as AssetView['status'],
    pairing: pairing as AssetView['pairing'],
    tagId,
    sort,
    layout,
  }
  const sortedRows = sortAssetRows(
    rows.map((row) => ({
      ...row,
      thumbUrl: renditionGenerationUrl(row.thumbUrl, renditionGeneration),
    })),
    sort
  )
  // biome-ignore lint/correctness/useExhaustiveDependencies: repository mutations invalidate the tag catalog.
  useEffect(() => {
    void TagService.ListTags(path)
      .then((t) => setTags(t ?? []))
      .catch(callbacks.current.onError)
  }, [path, refresh])
  useEffect(() => {
    if (!reveal) return
    const nextMode = reveal.folder === null ? 'all' : 'folders'
    const current = loadStateRef.current
    const willRefetch =
      current.mode !== nextMode ||
      (reveal.folder !== null && current.folder !== reveal.folder) ||
      current.search !== '' ||
      current.status !== '' ||
      current.pairing !== '' ||
      current.tagId !== 0
    if (reveal.preserveSelection && willRefetch)
      preserveSelectionAfterReveal.current = true
    setMode(nextMode)
    if (reveal.folder !== null) setFolder(reveal.folder)
    setSearch('')
    setStatus('')
    setPairing('')
    setTagId(0)
    setSelectedViewId('default-recent')
  }, [reveal])
  useEffect(() => {
    if (!navigatorModeRequest) return
    setMode(navigatorModeRequest.mode)
    if (navigatorModeRequest.layout) setLayout(navigatorModeRequest.layout)
    const densityDelta = navigatorModeRequest.densityDelta
    if (densityDelta !== undefined)
      setGalleryDensity((density) =>
        Math.max(0, Math.min(2, density + densityDelta))
      )
  }, [navigatorModeRequest])
  useEffect(() => {
    if (!searchFocusRequest) return
    setMode('all')
    requestAnimationFrame(() => searchInput.current?.focus())
  }, [searchFocusRequest])
  // biome-ignore lint/correctness/useExhaustiveDependencies: refresh explicitly invalidates repository listings.
  useEffect(() => {
    let cancelled = false
    async function load() {
      setLoading(true)
      setLoadError(false)
      const all = await LibraryService.ListImages(path, {
        search: '',
        // Pairing is derived from relationships in LibraryRow, not the legacy
        // canvas-coordinate placement flag accepted by the backend query.
        placement: '',
        status:
          mode === 'folders' || !status || status === 'missing'
            ? 'all'
            : status,
        tagId: mode === 'folders' ? 0 : tagId,
      })
      let list = (all ?? []).filter(
        (row) => mode === 'folders' || matchesAssetView(row, currentView)
      )
      if (cancelled) return
      if (mode !== 'folders' && search.trim()) {
        const { index } = await loadAssetSearch(path, refresh)
        const ids = new Set(index.search(search))
        list = list.filter((row) => ids.has(row.id))
      }
      if (mode === 'folders') {
        const d = await ImageService.ListDirectory(path, folder)
        if (!cancelled) setDirs(d?.dirs ?? [])
        // Capture the backend file order alongside the listing so a folder
        // preview can carousel in the same order ListDirectory returned.
        if (!cancelled) setFolderOrder((d?.files ?? []).map((file) => file.id))
        const ids = new Set(d?.files?.map((f) => f.id))
        list = list.filter((r) => ids.has(r.id))
      } else if (!cancelled) {
        setFolderOrder([])
      }
      if (!cancelled) {
        setRows(list)
        setLoading(false)
        callbacks.current.visible(sortAssetRows(list, sort).map((r) => r.id))
        const preserveSelection =
          preserveSelectionAfterReveal.current ||
          Boolean(preserveSelectionOnRefreshRef?.current)
        preserveSelectionAfterReveal.current = false
        if (preserveSelectionOnRefreshRef)
          preserveSelectionOnRefreshRef.current = false
        if (selection.surface === 'assets' && !preserveSelection) {
          const valid = new Set(list.map((row) => row.id))
          const reconciled = selection.ids.filter((id) => valid.has(id))
          if (reconciled.length !== selection.ids.length) select(reconciled)
        }
      }
    }
    void load().catch((error) => {
      if (!cancelled) {
        setLoading(false)
        setLoadError(true)
        setRows([])
        callbacks.current.onError(error)
      }
    })
    return () => {
      cancelled = true
    }
  }, [
    path,
    mode,
    folder,
    search,
    status,
    pairing,
    tagId,
    sort,
    refresh,
    retryCount,
  ])
  const selected = selection.surface === 'assets' ? selection.ids : []
  const activeFilterCount =
    Number(Boolean(search)) +
    Number(Boolean(status) && status !== 'all') +
    Number(Boolean(pairing)) +
    Number(tagId > 0)
  const tagName = tags.find((tag) => tag.id === tagId)?.name
  const { dropInto, renameAsset } = useLibraryFileActions({
    path,
    rows,
    menuRow: itemMenu?.row,
    change,
    onError,
    preserveSelectionOnRefreshRef,
  })
  function saveAssetView(id: string, name: string) {
    if (!viewsLoaded) return
    const saved: AssetView = {
      ...currentView,
      id: savedViewIds.has(id) ? id : crypto.randomUUID(),
      name,
    }
    saveView(saved, setSelectedViewId)
  }
  function selectAssetView(id: string) {
    const view = views.find((candidate) => candidate.id === id)
    if (!view) return
    setSelectedViewId(id)
    setMode('all')
    setSearch(view.search)
    setStatus(view.status === 'all' ? '' : view.status)
    setPairing(view.pairing)
    setTagId(view.tagId)
    setSort(view.sort)
    setLayout(view.layout)
  }
  function deleteAssetView(id: string) {
    if (!viewsLoaded || !savedViewIds.has(id)) return
    deleteView(id, selectAssetView)
  }
  function setOverlay(key: keyof typeof overlays, checked: boolean) {
    setOverlays((current) => ({ ...current, [key]: checked }))
  }
  function openItemMenu(
    assetIds: number[],
    x: number,
    y: number,
    opener: HTMLElement | null = null
  ) {
    const ids = [...new Set(assetIds)]
    const row = rows.find((item) => item.id === ids[0])
    if (!row || !ids.length) return
    setItemMenu({ assetIds: ids, repoPath: path, folder, row, opener, x, y })
  }
  function targetForMenu(
    activeMenu: AssetContextMenuState,
    returnFocusTo: HTMLElement | null = null
  ): AssetActionTarget {
    const rowMap = new Map(rows.map((item) => [item.id, item]))
    const records = activeMenu.assetIds
      .map((id) =>
        id === activeMenu.row.id
          ? (rowMap.get(id) ?? activeMenu.row)
          : rowMap.get(id)
      )
      .filter((item): item is LibraryRow => Boolean(item))
    return {
      repoPath: activeMenu.repoPath,
      ids: [...activeMenu.assetIds],
      origin: 'assets',
      records: records.length ? records : [activeMenu.row],
      returnFocusTo,
    }
  }
  return (
    <div
      className="flex min-h-0 flex-1 flex-col text-xs"
      onPointerDownCapture={(event) => {
        if (
          event.button === 0 &&
          selection.surface !== 'assets' &&
          !(
            event.target instanceof Element &&
            event.target.closest('[role="menu"], [role="dialog"]')
          )
        )
          select([])
      }}
    >
      <div className="flex p-2">
        {['all', 'folders'].map((m) => (
          <button
            type="button"
            key={m}
            aria-pressed={mode === m}
            onClick={() => setMode(m)}
            className="h-8 flex-1 rounded-sm px-2 font-semibold text-ink-muted outline-none transition-colors hover:bg-black/[0.03] focus-visible:ring-2 focus-visible:ring-primary/40 aria-pressed:bg-primary-soft aria-pressed:text-ink"
          >
            {m === 'all' ? <Trans>All Assets</Trans> : <Trans>Folders</Trans>}
          </button>
        ))}
      </div>
      <LibraryFilterControls
        mode={mode}
        views={views}
        savedViewIds={savedViewIds}
        selectedViewId={selectedViewId}
        viewsLoaded={viewsLoaded}
        viewsLoadError={viewsLoadError}
        saveStatus={saveStatus}
        sort={sort}
        layout={layout}
        galleryDensity={galleryDensity}
        imageFit={imageFit}
        overlays={overlays}
        onSelectView={selectAssetView}
        onRetryLoad={retryLoad}
        onSaveView={saveAssetView}
        onDeleteView={deleteAssetView}
        onSortChange={setSort}
        onLayoutChange={setLayout}
        onDensityChange={setGalleryDensity}
        onFitChange={setImageFit}
        onOverlayChange={setOverlay}
        searchRef={searchInput}
        search={search}
        onSearchChange={setSearch}
        filtersOpen={filtersOpen}
        onFiltersOpenChange={setFiltersOpen}
        status={status}
        onStatusChange={setStatus}
        pairing={pairing}
        onPairingChange={setPairing}
        tagId={tagId}
        onTagChange={setTagId}
        tags={tags}
        activeFilterCount={activeFilterCount}
        tagName={tagName}
        folder={folder}
        dirs={dirs}
        onFolderChange={setFolder}
        onDropInto={dropInto}
      />
      <div className="px-2 pb-1 text-[11px] text-ink-subtle">
        <span>
          {plural(sortedRows.length, { one: '# asset', other: '# assets' })}
        </span>
        {
          <span className="ml-2">
            {plural(selected.length, {
              one: '# selected',
              other: '# selected',
            })}
          </span>
        }
        {sortedRows.length > 0 && !loading && !loadError && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="ml-2 h-auto px-0 underline"
            onClick={() => select(sortedRows.map((row) => row.id))}
          >
            {mode === 'all' ? (
              <Trans>Select all results</Trans>
            ) : (
              <Trans>Select all files in folder</Trans>
            )}
          </Button>
        )}
      </div>
      {layout === 'gallery' && mode === 'all' && sortedRows.length > 0 ? (
        <AssetGallery
          path={path}
          rows={sortedRows}
          selected={selected}
          select={select}
          density={galleryDensity}
          fit={imageFit}
          overlays={overlays}
          onContextMenu={openItemMenu}
          reveal={reveal}
        />
      ) : (
        <AssetList
          path={path}
          rows={sortedRows}
          selected={selected}
          search={search}
          status={status}
          pairing={pairing}
          tagId={tagId}
          mode={mode}
          loading={loading}
          error={loadError}
          onRetry={() => setRetryCount((count) => count + 1)}
          onSelect={select}
          onContextMenu={openItemMenu}
          reveal={reveal}
          // Double-click previews from the folder view (single click stays
          // selection, matching the list's existing interaction). Gallery
          // only renders in 'all' mode, so only the list needs the hook.
          onPreview={
            mode === 'folders'
              ? (id) => onPreview(id, folder, folderOrder)
              : undefined
          }
        />
      )}
      <LibraryContextMenu
        menu={itemMenu}
        mode={mode}
        rows={rows}
        itemActions={itemMenu ? itemActions(targetForMenu(itemMenu)) : []}
        onClose={() => setItemMenu(null)}
        onRename={renameAsset}
        onRunAction={(action, activeMenu, returnFocusTo) =>
          void onRunAction(action.id, targetForMenu(activeMenu, returnFocusTo))
        }
      />
    </div>
  )
})
