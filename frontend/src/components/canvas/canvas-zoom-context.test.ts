import { afterEach, expect, it } from 'bun:test'
import { act, cleanup, render, screen } from '@testing-library/react'
import { createElement, useContext } from 'react'
import { previewTierForNode } from '../../lib/preview-tier'
import { CanvasZoomContext, useCanvasZoom } from './canvas-zoom-context'

afterEach(cleanup)

let syncViewport: (zoom: number) => void = () => {}
let contextRenders = 0

function ZoomProbe() {
  const zoom = useContext(CanvasZoomContext)
  contextRenders++
  return createElement(
    'output',
    {
      'data-testid': 'zoom',
      'data-tier': String(previewTierForNode(700, 400, 2400, 1200, zoom, 1)),
    },
    String(zoom)
  )
}

function Provider() {
  const { zoom, updateZoom } = useCanvasZoom()
  syncViewport = updateZoom
  return createElement(
    CanvasZoomContext.Provider,
    { value: zoom },
    createElement(ZoomProbe)
  )
}

it('syncs a restored non-1 zoom before pan and ignores pan-only updates', () => {
  contextRenders = 0
  render(createElement(Provider))
  act(() => syncViewport(0.15)) // ReactFlow onInit supplies the restored viewport.
  expect(screen.getByTestId('zoom').textContent).toBe('0.15')
  const rendersAtRestoredZoom = contextRenders
  act(() => syncViewport(0.15)) // A pan changes x/y, not zoom.
  expect(contextRenders).toBe(rendersAtRestoredZoom)
  expect(screen.getByTestId('zoom').getAttribute('data-tier')).toBe(
    String(previewTierForNode(700, 400, 2400, 1200, 0.15, 1))
  )
})
