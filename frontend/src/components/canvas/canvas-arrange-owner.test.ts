import { afterEach, expect, it, mock, spyOn } from 'bun:test'
import { ImageService } from '../../../bindings/loom/internal/service'
import { createCanvasBoardOwner } from './canvas-board-owner'

afterEach(() => mock.restore())

it('serializes layout with mode changes and rejects an obsolete board', async () => {
  const stored = { imageId: 1, x: null, y: null, w: null, h: null }
  const before = { imageId: 1, x: 100, y: 200, w: 250, h: 180 }
  const after = { ...before, x: 10, y: 20 }
  spyOn(ImageService, 'LoadCanvas').mockResolvedValue({
    images: [{ id: 1 }],
    relationships: [],
    groups: [],
  } as never)
  spyOn(ImageService, 'GetLayoutSnapshot').mockResolvedValue({
    revision: 'revision',
    relationships: [],
    images: [{ id: 1, width: 640, height: 480, geometry: stored }],
  } as never)
  const write = spyOn(
    ImageService,
    'SetGeometryFromDisplayAtRevision'
  ).mockResolvedValue(undefined as never)
  const owner = createCanvasBoardOwner('/repo')
  const board = await owner.refresh()
  if (!board) throw new Error('missing board')
  owner.setMode('edit')
  await owner.execute(() =>
    owner.commitDisplayedLayout(board, [before], [before], () => {
      throw new Error('no-op published')
    })
  )
  expect(write).not.toHaveBeenCalled()
  const toView = owner.execute(async () => owner.setMode('view'))
  const arrange = owner.execute(() =>
    owner.commitDisplayedLayout(board, [before], [after], () => {
      throw new Error('View published')
    })
  )
  await Promise.all([toView, arrange])
  expect(write).not.toHaveBeenCalled()
  owner.setMode('edit')
  await owner.refresh()
  await expect(
    owner.execute(() =>
      owner.commitDisplayedLayout(board, [before], [after], () => {})
    )
  ).rejects.toThrow('Canvas changed')
  expect(write).not.toHaveBeenCalled()
  owner.dispose()
})

it('rejects a graph change while a guarded layout write is pending', async () => {
  const stored = { imageId: 1, x: 0, y: 0, w: 150, h: 110 }
  const after = { ...stored, x: 20 }
  let revision = 'old'
  let release = () => {}
  let started = () => {}
  const gate = new Promise<void>((resolve) => {
    release = resolve
  })
  const writing = new Promise<void>((resolve) => {
    started = resolve
  })
  spyOn(ImageService, 'LoadCanvas').mockResolvedValue({
    images: [{ id: 1 }],
    relationships: [],
    groups: [],
  } as never)
  spyOn(ImageService, 'GetLayoutSnapshot').mockImplementation(
    () =>
      Promise.resolve({
        revision,
        relationships: [],
        images: [{ id: 1, width: 640, height: 480, geometry: stored }],
      }) as never
  )
  spyOn(ImageService, 'SetGeometryFromDisplayAtRevision').mockImplementation(
    async (_path, expectedRevision) => {
      started()
      await gate
      if (revision !== expectedRevision) throw new Error('stale revision')
      return undefined as never
    }
  )
  const owner = createCanvasBoardOwner('/repo')
  const board = await owner.refresh()
  if (!board) throw new Error('missing board')
  owner.setMode('edit')
  const accept = mock(() => {})
  const operation = owner.execute(() =>
    owner.commitDisplayedLayout(board, [stored], [after], accept)
  )
  await writing
  revision = 'changed graph'
  await owner.refresh()
  release()
  await expect(operation).rejects.toThrow('stale revision')
  expect(accept).not.toHaveBeenCalled()
  expect(owner.getSnapshot()?.snapshot.revision).toBe('changed graph')
  owner.dispose()
})

it('commits projection settings when displayed geometry is unchanged', async () => {
  const geometry = { imageId: 1, x: 100, y: 200, w: 250, h: 180 }
  spyOn(ImageService, 'LoadCanvas').mockResolvedValue({
    images: [{ id: 1 }],
    relationships: [],
    groups: [],
  } as never)
  spyOn(ImageService, 'GetLayoutSnapshot').mockResolvedValue({
    revision: 'revision',
    relationships: [],
    images: [{ id: 1, width: 640, height: 480, geometry }],
  } as never)
  const geometryWrite = spyOn(
    ImageService,
    'SetGeometryFromDisplayAtRevision'
  ).mockResolvedValue(undefined as never)
  const settingsWrite = spyOn(
    ImageService,
    'SetGeometryFromDisplayAtRevisionWithSettings'
  ).mockResolvedValue(undefined as never)
  const owner = createCanvasBoardOwner('/repo')
  const board = await owner.refresh()
  if (!board) throw new Error('missing board')
  owner.setMode('edit')
  const accept = mock()
  const projectionSettings = {
    canvas_projection_group_spacing: '240',
  }

  await owner.execute(() =>
    owner.commitDisplayedLayout(
      board,
      [geometry],
      [geometry],
      accept,
      false,
      projectionSettings
    )
  )

  expect(settingsWrite).toHaveBeenCalledWith(
    '/repo',
    'revision',
    [geometry],
    [geometry],
    [geometry],
    projectionSettings
  )
  expect(geometryWrite).not.toHaveBeenCalled()
  expect(accept).toHaveBeenCalledTimes(1)
  owner.dispose()
})
