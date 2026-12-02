import { t } from '@lingui/core/macro'
import { Trans } from '@lingui/react/macro'
import type { Edge, Node, ReactFlowInstance } from '@xyflow/react'
import type { Dispatch, MutableRefObject, SetStateAction } from 'react'
import type {
  CanvasData,
  ImageInfo,
  RepoInfo,
} from '../../../bindings/loom/internal/service'
import { filesToMedia } from '../../lib/clipboard'
import type { Selection } from '../../lib/selection'
import type { useUndoActions } from '../../lib/use-undo'
import {
  alignCanvas,
  arrangeCanvas,
  isCanvasRelationshipDrag as isRelationshipDrag,
  targetAt,
  validateRelationshipTarget,
} from './canvas-board-operations'
import { CanvasMainSurface } from './canvas-main-surface'
import { CanvasOverlays } from './canvas-overlays'
import { CanvasToolbar } from './canvas-toolbar'
import { DetailPanel } from './detail-panel'
import { ImageNode } from './image-node'
import { LibraryPanel } from './library-panel'
import { ShelfPanel } from './shelf-panel'
import type { useCanvasAssetOperations } from './use-canvas-asset-operations'
import type { useCanvasBoardModel } from './use-canvas-board-model'
import type { useCanvasCamera } from './use-canvas-camera'
import type { useCanvasRepository } from './use-canvas-repository'
import { useCanvasWorkspaceCommands } from './use-canvas-workspace-commands'
import type { useCanvasWorkspaceState } from './use-canvas-workspace-state'
import type { useInspectorFieldSubmission } from './use-inspector-field-submission'

const nodeTypes = { image: ImageNode }

interface Props {
  repo: RepoInfo
  camera: ReturnType<typeof useCanvasCamera>
  flow: ReactFlowInstance
  host: MutableRefObject<HTMLDivElement | null>
  data: CanvasData
  renditionGeneration: number
  onRenditionsInvalidated: () => void
  nodes: Node[]
  setNodes: Dispatch<SetStateAction<Node[]>>
  edges: Edge[]
  setEdges: Dispatch<SetStateAction<Edge[]>>
  selection: Selection
  setSelection: Dispatch<SetStateAction<Selection>>
  selectionRef: MutableRefObject<Selection>
  expanded: number | null
  setExpanded: Dispatch<SetStateAction<number | null>>
  modifiedMarquee: MutableRefObject<{ active: boolean; anchor: number[] }>
  workspaceState: ReturnType<typeof useCanvasWorkspaceState>
  repository: ReturnType<typeof useCanvasRepository>
  assetOperations: ReturnType<typeof useCanvasAssetOperations>
  selectAssets: (ids: number[]) => void
  groupMembers: (id: number) => number[]
  selectedIds: () => number[]
  boardModel: ReturnType<typeof useCanvasBoardModel>
  submitInspectorField: ReturnType<typeof useInspectorFieldSubmission>
  undoActions: ReturnType<typeof useUndoActions>
  assetSelectionRecords: { key: string; records: ImageInfo[] }
  updateZoomCompensation: (zoom: number) => void
  submissionScopeRef: MutableRefObject<{ key: string; revision: number }>
}

export function CanvasWorkspaceContent(props: Props) {
  const {
    repo,
    camera,
    flow,
    host,
    data,
    renditionGeneration,
    onRenditionsInvalidated,
    nodes,
    setNodes,
    edges,
    setEdges,
    selection,
    setSelection,
    selectionRef,
    expanded,
    setExpanded,
    modifiedMarquee,
    workspaceState,
    repository,
    assetOperations,
    selectAssets,
    groupMembers,
    selectedIds,
    boardModel,
    submitInspectorField,
    undoActions,
    assetSelectionRecords,
    updateZoomCompensation,
    submissionScopeRef,
  } = props
  const { report, reload, reloadForData, run, assetSelectionKey } = repository
  const {
    compressIds,
    setCompressIds,
    purgeIds,
    setPurgeIds,
    trashIds,
    setTrashIds,
    lifecyclePending,
    setLifecyclePending,
    lifecyclePendingRef,
    pendingRecentAction,
    previewImageId,
    setPreviewImageId,
    previewInfoOpen,
    setPreviewInfoOpen,
    assetsOpen,
    inspectorOpen,
    assetsPinned,
    inspectorPinned,
    focusCanvas,
    setFocusCanvas,
    paletteOpen,
    perfHud,
    setPerfHud,
    settingsSection,
    setSettingsSection,
    shortcutsOnly,
    paletteInitialQuery,
    recentActionIds,
    inspectorCommandRequest,
    repoMenuOpen,
    setRepoMenuOpen,
    repoMenuRef,
    searchFocusRequest,
    repoOpenRequest,
    navigatorModeRequest,
    paletteAssets,
    setPaletteAssetMode,
    paletteAssetsLoading,
    paletteAssetsError,
    setPaletteAssetRequest,
    importInput,
    openAssets,
    closeAssets,
    closeInspector,
    handleInspectorCommandRequest,
    openPalette,
    changePaletteOpen,
    menu,
    setMenu,
    reveal,
    setReveal,
    relation,
    pendingDragNode,
    dragTargetRaf,
    zoomRaf,
    pendingZoom,
    relationshipPreview,
    setRelationshipPreview,
    target,
    updateTarget,
    refresh,
    error,
    space,
    ready,
    setError,
  } = workspaceState
  const {
    isCanvasNodeSelected,
    displayNodes,
    displayEdges,
    selectedCanvasNodeIds,
    setHoveredNodeId,
  } = boardModel
  const { paste, importMedia, pickImportFiles, finishTrash, confirmPurge } =
    assetOperations

  const validTarget = (source: number, id: string) =>
    validateRelationshipTarget(source, id, data, groupMembers)
  const arrange = (nodeIds?: string[]) =>
    boardModel.owner.getMode() !== 'legacy'
      ? boardModel.arrangeEdit(nodeIds)
      : arrangeCanvas(repo.path, nodes, edges, data, reload, nodeIds)
  const alignHorizontal = () =>
    alignCanvas('horizontal', repo.path, displayNodes, data, reload)
  const alignVertical = () =>
    alignCanvas('vertical', repo.path, displayNodes, data, reload)
  function handleLocate(node: Node) {
    setMenu(null)
    openAssets()
    const imageId = Number(node.id)
    selectAssets([imageId])
    setReveal({ id: imageId, folder: null })
    const live = boardModel.mode === 'legacy' ? node : flow.getNode(node.id)
    if (!live) return
    void camera
      .center(
        live.position.x + (live.measured?.width ?? live.width ?? 150) / 2,
        live.position.y + (live.measured?.height ?? live.height ?? 110) / 2
      )
      .catch(report)
  }
  function handlePreview(node: Node) {
    workspaceState.setPreviewOrigin({ surface: 'canvas' })
    workspaceState.setPreviewFolderOrder(null)
    setPreviewImageId(Number(node.id))
  }
  function handleFolderPreview(
    imageId: number,
    folder: string,
    orderedIds: number[]
  ) {
    workspaceState.setPreviewOrigin({ surface: 'folder', folder })
    workspaceState.setPreviewFolderOrder(orderedIds)
    setPreviewImageId(imageId)
  }
  const fitAll = async () => {
    await camera.fit(displayNodes, true)
  }
  const fitSelection = async () => {
    await camera.fit(displayNodes.filter(isCanvasNodeSelected))
  }
  const resetZoom = async () => {
    await camera.camera.move(async () => {
      const viewport = flow.getViewport()
      const x = (host.current?.clientWidth ?? 0) / 2
      const y = (host.current?.clientHeight ?? 0) / 2
      return {
        x: x - (x - viewport.x) / viewport.zoom,
        y: y - (y - viewport.y) / viewport.zoom,
        zoom: 1,
      }
    })
  }
  const zoomBy = async (factor: number) => {
    await camera.camera.move(async () => ({
      ...flow.getViewport(),
      zoom: Math.max(0.05, Math.min(4, flow.getZoom() * factor)),
    }))
  }
  function toggleFocusMode() {
    setFocusCanvas((focused) => !focused)
    requestAnimationFrame(() => host.current?.focus())
  }
  const workspaceCommands = useCanvasWorkspaceCommands({
    repo,
    host,
    data,
    selection,
    workspaceState,
    boardModel,
    assetOperations,
    report,
    reload,
    assetSelectionKey,
    assetSelectionRecords,
    view: {
      fitAll,
      fitSelection,
      resetZoom,
      zoomBy,
      arrange,
      alignHorizontal,
      alignVertical,
      toggleFocusMode,
      cameraIntent: camera.camera,
    },
    selectionActions: {
      selectAssets,
      setSelection,
      setExpanded,
      expanded,
      selectedIds,
      handlePreview,
      handleLocate,
      undoActions,
    },
  })
  const {
    actionCatalog,
    defaultShortcuts,
    actionById,
    executeActionById,
    runDockAction,
    setAssetsOpenAction,
    setAssetsPinnedAction,
    setInspectorOpenAction,
    setInspectorPinnedAction,
    markAssetsVisible,
    compressAssets,
    showCommandsAction,
    goDetail,
    runPaletteAction,
    choosePaletteAsset,
    menuItems,
    preview,
  } = workspaceCommands
  const {
    images: previewImages,
    index: previewIndex,
    relatedImages,
    jumpTo: handlePreviewJump,
    close: closePreview,
  } = preview
  return (
    <div className="relative h-screen overflow-hidden bg-surface-canvas text-ink">
      {error && (
        <div
          role="alert"
          className="absolute left-1/2 top-16 z-40 flex max-w-[min(620px,calc(100vw-24px))] -translate-x-1/2 items-center gap-3 rounded-md border border-danger/30 bg-card px-3 py-2 text-sm shadow-lg"
        >
          {error}
          <button type="button" onClick={() => setError('')}>
            <Trans>Dismiss</Trans>
          </button>
        </div>
      )}
      <div className="absolute inset-0">
        <ShelfPanel
          title={t`Assets`}
          side="left"
          open={assetsOpen}
          onOpenChange={setAssetsOpenAction}
          pinned={assetsPinned}
          onPinnedChange={setAssetsPinnedAction}
          focusHidden={focusCanvas}
          shortcutHint={actionById.get('toggle-assets')?.shortcut}
        >
          <LibraryPanel
            key={repo.path}
            path={repo.path}
            selection={selection}
            select={selectAssets}
            refresh={refresh}
            renditionGeneration={renditionGeneration}
            onError={report}
            visible={markAssetsVisible}
            reveal={reveal}
            change={reload}
            compress={compressAssets}
            searchFocusRequest={searchFocusRequest}
            navigatorModeRequest={navigatorModeRequest}
            onShowCommands={showCommandsAction}
            onPreview={handleFolderPreview}
          />
        </ShelfPanel>
        <CanvasMainSurface
          camera={camera}
          updateProjectionViewport={boardModel.updateProjectionViewport}
          repoPath={repo.path}
          owner={boardModel.owner}
          mode={boardModel.mode}
          flow={flow}
          data={data}
          setNodes={setNodes}
          setEdges={setEdges}
          setSelection={setSelection}
          selectionRef={selectionRef}
          setExpanded={setExpanded}
          space={space}
          ready={ready}
          inspectorOpen={inspectorOpen}
          inspectorPinned={inspectorPinned}
          focusCanvas={focusCanvas}
          closeInspector={closeInspector}
          host={host}
          modifiedMarquee={modifiedMarquee}
          nodeTypes={nodeTypes}
          displayNodes={displayNodes}
          displayEdges={displayEdges}
          isCanvasNodeSelected={isCanvasNodeSelected}
          selectedCanvasNodeIds={selectedCanvasNodeIds}
          targetAt={targetAt}
          isRelationshipDrag={isRelationshipDrag}
          validTarget={validTarget}
          relation={relation}
          relationshipPreview={relationshipPreview}
          setRelationshipPreview={setRelationshipPreview}
          updateTarget={updateTarget}
          target={target}
          run={run}
          paste={paste}
          dragTargetRaf={dragTargetRaf}
          pendingDragNode={pendingDragNode}
          reloadForData={reloadForData}
          report={report}
          setError={setError}
          assetsPinned={assetsPinned}
          closeAssets={closeAssets}
          updateZoomCompensation={updateZoomCompensation}
          zoomRaf={zoomRaf}
          pendingZoom={pendingZoom}
          menu={menu}
          menuItems={menuItems}
          setMenu={setMenu}
          setHoveredNodeId={setHoveredNodeId}
          handlePreview={handlePreview}
          actionById={actionById}
          runDockAction={runDockAction}
          perfHud={perfHud}
          setPerfHud={setPerfHud}
        />
        <ShelfPanel
          title={t`Inspector`}
          deferOpeningFocus={inspectorCommandRequest?.pending ?? false}
          side="right"
          open={inspectorOpen}
          onOpenChange={setInspectorOpenAction}
          pinned={inspectorPinned}
          onPinnedChange={setInspectorPinnedAction}
          focusHidden={focusCanvas}
          shortcutHint={actionById.get('toggle-inspector')?.shortcut}
        >
          <DetailPanel
            open={inspectorOpen}
            path={repo.path}
            data={data}
            graphOrder={
              boardModel.mode === 'legacy' ? undefined : boardModel.graphOrder
            }
            selection={selection}
            change={reload}
            go={goDetail}
            onError={report}
            commandRequest={inspectorCommandRequest}
            onCommandRequestHandled={handleInspectorCommandRequest}
            onAction={runDockAction}
            onSubmitField={submitInspectorField}
            selectionRevision={submissionScopeRef.current.revision}
            restoreEnabled={
              actionById.get('restore-from-trash')?.enabled ?? false
            }
            canMutateRelationships={() =>
              boardModel.owner.allows('relationship')
            }
          />
        </ShelfPanel>
      </div>
      <CanvasToolbar
        mode={boardModel.mode}
        ready={ready && boardModel.mode !== 'legacy'}
        onModeChange={(mode) => {
          void boardModel.transitionMode(mode).catch(report)
        }}
        repo={repo}
        repoOpenRequest={repoOpenRequest}
        focusCanvas={focusCanvas}
        assetsOpen={assetsOpen}
        inspectorOpen={inspectorOpen}
        repoMenuOpen={repoMenuOpen}
        setRepoMenuOpen={setRepoMenuOpen}
        repoMenuRef={repoMenuRef}
        importInput={importInput}
        actionShortcut={(id) => actionById.get(id)?.shortcut}
        openPalette={openPalette}
        executeActionById={executeActionById}
        toggleFocusMode={toggleFocusMode}
        onPickImportFiles={() => {
          void pickImportFiles(() => importInput.current?.click()).catch(report)
        }}
        onImportFiles={(files) => {
          void filesToMedia(files).then(importMedia).catch(report)
        }}
      />
      <CanvasOverlays
        repoPath={repo.path}
        promptLibraryOpen={workspaceState.promptLibraryOpen}
        setPromptLibraryOpen={workspaceState.setPromptLibraryOpen}
        actionCatalog={actionCatalog}
        defaultShortcuts={defaultShortcuts}
        paletteOpen={paletteOpen}
        shortcutsOnly={shortcutsOnly}
        paletteInitialQuery={paletteInitialQuery}
        recentActionIds={recentActionIds}
        paletteAssets={paletteAssets}
        setPaletteAssetMode={setPaletteAssetMode}
        refresh={refresh}
        paletteAssetsLoading={paletteAssetsLoading}
        paletteAssetsError={paletteAssetsError}
        retryPaletteAssets={() =>
          setPaletteAssetRequest((request) => request + 1)
        }
        changePaletteOpen={changePaletteOpen}
        runPaletteAction={runPaletteAction}
        choosePaletteAsset={choosePaletteAsset}
        settingsSection={settingsSection}
        closeSettings={() => setSettingsSection(null)}
        previewImageId={previewImageId}
        previewIndex={previewIndex}
        previewImages={previewImages}
        closePreview={closePreview}
        setPreviewImageId={setPreviewImageId}
        relatedImages={relatedImages}
        onPreviewJump={handlePreviewJump}
        previewInfoOpen={previewInfoOpen}
        setPreviewInfoOpen={setPreviewInfoOpen}
        data={data}
        canvasImageIds={
          boardModel.mode === 'legacy'
            ? undefined
            : displayNodes.map((node) => Number(node.id))
        }
        renditionGeneration={renditionGeneration}
        onRenditionsInvalidated={onRenditionsInvalidated}
        compressIds={compressIds}
        setCompressIds={setCompressIds}
        reload={reload}
        purgeIds={purgeIds}
        trashIds={trashIds}
        lifecyclePending={lifecyclePending}
        pendingRecentAction={pendingRecentAction}
        lifecyclePendingRef={lifecyclePendingRef}
        setPurgeIds={setPurgeIds}
        setTrashIds={setTrashIds}
        setLifecyclePending={setLifecyclePending}
        confirmPurge={confirmPurge}
        finishTrash={finishTrash}
        report={report}
      />
    </div>
  )
}
