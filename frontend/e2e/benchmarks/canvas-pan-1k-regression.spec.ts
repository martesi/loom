import { mkdir, writeFile } from 'node:fs/promises'
import path from 'node:path'
import type { Page } from '@playwright/test'
import { legacyServiceCall } from '../legacy-service'
import { expect, test } from '../test-fixtures'
import {
  assets,
  dropAssetRow,
  enterEdit,
  fixturePath,
  imageNodes,
  openAssetsShelf,
  openFixtureRepo,
} from '../test-helpers'

const resultPath = path.resolve(
  import.meta.dirname,
  '../../../.cache/e2e/1k-pan-regression.json'
)

type PanTrial = Awaited<ReturnType<typeof measurePan>> & {
  wrappersBeforePan: number
  wrappersAfterPan: number
  loadedImagesBeforePan: number
  loadedImagesAfterPan: number
}

const trialCount = 5

test.setTimeout(300_000)
test.use({ trace: 'off', screenshot: 'off' })

test('1k mounted image nodes keep zoomed-out pan responsive', async ({
  page,
}) => {
  await mkdir(path.dirname(resultPath), { recursive: true })
  const trials: PanTrial[] = []
  await page.setViewportSize({ width: 1280, height: 800 })
  await prepareBoard(page)
  const environment = await page.evaluate(() => {
    const canvas = document.createElement('canvas')
    const gl = canvas.getContext('webgl')
    const extension = gl?.getExtension('WEBGL_debug_renderer_info')
    return {
      width: innerWidth,
      height: innerHeight,
      dpr: devicePixelRatio,
      renderer: extension
        ? gl?.getParameter(extension.UNMASKED_RENDERER_WEBGL)
        : 'unavailable',
    }
  })
  expect(environment.width).toBe(1280)
  expect(environment.height).toBe(800)
  expect(environment.dpr).toBe(1)
  expect(environment.renderer).toMatch(/D3D12/i)
  const viewport = page.locator('.react-flow__viewport')
  for (let index = 0; index < trialCount; index++) {
    await resetTrial(page)
    await expect
      .poll(() => loadedImageCount(page), { timeout: 30_000 })
      .toBe(1000)
    await page.waitForTimeout(500)
    const beforeCamera = await readCamera(viewport)
    expect(beforeCamera.zoom).toBeCloseTo(0.15)
    const wrappersBeforePan = await imageNodes(page).count()
    expect(wrappersBeforePan).toBe(1000)
    const loadedImagesBeforePan = await loadedImageCount(page)
    const trial = await measurePan(page, viewport, index)
    expect(trial.cameraDisplacementPx).toBeGreaterThan(100)
    expect(trial.frameGapsMs.length).toBeGreaterThanOrEqual(30)
    trials.push({
      ...trial,
      wrappersBeforePan,
      wrappersAfterPan: await imageNodes(page).count(),
      loadedImagesBeforePan,
      loadedImagesAfterPan: await loadedImageCount(page),
    })
    expect(trial.beforeCamera.x).toBe(0)
    expect(trial.beforeCamera.y).toBe(0)
    expect(trial.cameraDisplacementPx).toBe(720)
  }
  const medianP95Ms = median(trials.map((trial) => trial.p95Ms))
  const medianP50Ms = median(trials.map((trial) => trial.p50Ms))
  const medianOver34MsRatePct = median(
    trials.map((trial) => trial.over34MsRatePct)
  )
  const medianMainThreadScriptingMs = median(
    trials.map((trial) => trial.mainThreadScriptingMs)
  )
  const result = {
    fixture: 'benchmark-1k-fixtures',
    nodeCount: 1000,
    environment,
    trials,
    medianP95Ms,
    medianP50Ms,
    medianOver34MsRatePct,
    medianMainThreadScriptingMs,
  }
  await writeFile(resultPath, `${JSON.stringify(result, null, 2)}\n`)
  console.log(`\n1k canvas pan regression\n${JSON.stringify(result, null, 2)}`)

  // Matched D3D12 five-trial runs had run medians of 1057.9–1116.3ms on
  // origin/main and 990.6–1006.6ms on the fix. 1032ms is between those
  // observed ranges. Keep p95 as a diagnostic; assert on scripting cost
  // rather than the overlapping, noisy frame-gap percentiles.
  expect(medianMainThreadScriptingMs).toBeLessThan(1032)
})

async function prepareBoard(page: Page) {
  await openFixtureRepo(page, 'benchmark-1k-fixtures', { drawers: 'both' })
  await enterEdit(page)
  await openAssetsShelf(page)
  await expect(assets(page)).toHaveCount(1000, { timeout: 300_000 })
  const alreadyPlaced =
    (await page
      .locator('.react-flow')
      .getAttribute('data-total-image-nodes')) === '1000'
  if (!alreadyPlaced) {
    await assets(page).first().click()
    await assets(page)
      .last()
      .click({ modifiers: ['Shift'] })
    await expect(page.locator('[role=option][aria-selected=true]')).toHaveCount(
      1000
    )
    await dropAssetRow(page, assets(page).last(), { x: 200, y: 160 })
  }

  const fixture = await fixturePath('benchmark-1k-fixtures')
  const positions = Array.from({ length: 1000 }, (_, index) => ({
    imageId: index + 1,
    x: (index % 32) * 190,
    y: Math.floor(index / 32) * 140,
  }))
  await legacyServiceCall<void>(page, 'imageservice.ts', 'SetPositions', [
    fixture,
    positions,
  ])
  await legacyServiceCall<void>(page, 'imageservice.ts', 'SetViewport', [
    fixture,
    { x: 0, y: 0, zoom: 0.15 },
  ])
  await page.reload()
  await expect(page.locator('.react-flow')).toHaveAttribute(
    'data-total-image-nodes',
    '1000',
    { timeout: 30_000 }
  )
  await expect.poll(() => imageNodes(page).count()).toBe(1000)

  await closeDrawers(page)
}

async function resetTrial(page: Page) {
  const fixture = await fixturePath('benchmark-1k-fixtures')
  await legacyServiceCall<void>(page, 'imageservice.ts', 'SetViewport', [
    fixture,
    { x: 0, y: 0, zoom: 0.15 },
  ])
  await page.reload()
  await expect(page.locator('.react-flow')).toHaveAttribute(
    'data-total-image-nodes',
    '1000',
    { timeout: 30_000 }
  )
  await expect.poll(() => imageNodes(page).count()).toBe(1000)
  await closeDrawers(page)
}

async function closeDrawers(page: Page) {
  await page.keyboard.press('Escape')
  if (
    (await page
      .locator('aside[aria-label="Assets"]')
      .getAttribute('data-visible')) === 'true'
  ) {
    await page.getByTestId('toggle-assets-shelf').click()
  }
  await expect(page.locator('aside[data-visible="true"]')).toHaveCount(0)
}

async function measurePan(
  page: Page,
  viewport: ReturnType<Page['locator']>,
  _index: number
) {
  const beforeCamera = await readCamera(viewport)
  await page.evaluate(() => {
    ;(window as typeof window & { __stopPanFrames?: boolean }).__stopPanFrames =
      false
  })
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('Tracing.start', {
    categories:
      'devtools.timeline,blink.user_timing,loading,disabled-by-default-devtools.timeline.frame',
    transferMode: 'ReturnAsStream',
  })
  const frameCollector = collectFrameTimes(page)
  const direction = -1
  const panStart = await panStartPoint(page)
  await page.mouse.move(panStart.x, panStart.y)
  await page.evaluate(() => {
    ;(document.activeElement as HTMLElement | null)?.blur()
  })
  await page.keyboard.down('Space')
  await expect(page.locator('.react-flow__pane')).toHaveClass(/\bdraggable\b/)
  await page.mouse.down()
  const dragStart = await page.evaluate(() => performance.now())
  for (let move = 1; move <= 40; move++) {
    await page.mouse.move(panStart.x + direction * move * 18, panStart.y)
    await page.waitForTimeout(16)
  }
  await page.mouse.up()
  await page.keyboard.up('Space')
  const dragEnd = await page.evaluate(() => performance.now())
  await page.evaluate(() => {
    ;(window as typeof window & { __stopPanFrames?: boolean }).__stopPanFrames =
      true
  })
  const collectedFrames = await frameCollector
  const frameGapsMs = collectedFrames
    .slice(1)
    .map((time, frame) => ({ time, gap: time - collectedFrames[frame] }))
    .filter(({ time }) => time >= dragStart && time <= dragEnd)
    .map(({ gap }) => gap)
    .sort((left, right) => left - right)
  expect(frameGapsMs.length).toBeGreaterThanOrEqual(30)
  const traceComplete = new Promise<{ stream?: string }>((resolve) => {
    cdp.on('Tracing.tracingComplete', resolve)
  })
  await cdp.send('Tracing.end')
  const { stream } = await traceComplete
  if (!stream) throw new Error('CDP tracing did not return a trace stream')
  const traceChunks: string[] = []
  while (true) {
    const chunk = await cdp.send('IO.read', { handle: stream })
    traceChunks.push(chunk.data)
    if (chunk.eof) break
  }
  await cdp.send('IO.close', { handle: stream })
  await cdp.detach()
  const trace = JSON.parse(traceChunks.join('')) as {
    traceEvents: Array<{ name?: string; ph?: string; dur?: number }>
  }
  const mainThreadScriptingMs =
    trace.traceEvents
      .filter((event) => event.name === 'FunctionCall' && event.ph === 'X')
      .reduce((total, event) => total + (event.dur ?? 0), 0) / 1000
  await writeFile(
    resultPath.replace(/\.json$/, `-${_index + 1}.trace.json`),
    traceChunks.join('')
  )

  const afterCamera = await readCamera(viewport)
  const cameraDisplacementPx =
    Math.abs(afterCamera.x - beforeCamera.x) +
    Math.abs(afterCamera.y - beforeCamera.y)
  const percentile = (percent: number) =>
    frameGapsMs[
      Math.min(frameGapsMs.length - 1, Math.floor(percent * frameGapsMs.length))
    ]
  const over34MsCount = frameGapsMs.filter((gap) => gap > 34).length
  return {
    beforeCamera,
    afterCamera,
    cameraDisplacementPx,
    sampleCount: frameGapsMs.length,
    p50Ms: percentile(0.5),
    p95Ms: percentile(0.95),
    p99Ms: percentile(0.99),
    maxMs: Math.max(...frameGapsMs),
    over34MsCount,
    over34MsRatePct: (100 * over34MsCount) / frameGapsMs.length,
    mainThreadScriptingMs,
    frameGapsMs,
  }
}

function median(values: number[]) {
  const sorted = [...values].sort((left, right) => left - right)
  return sorted[Math.floor(sorted.length / 2)]
}

async function readCamera(viewport: ReturnType<Page['locator']>) {
  return viewport.evaluate((element) => {
    const style = element.getAttribute('style') ?? ''
    const number = '[-+]?(?:\\d+\\.?\\d*|\\.\\d+)(?:e[-+]?\\d+)?'
    const translate = style.match(
      new RegExp(`translate\\((${number})px,\\s*(${number})px\\)`)
    )
    const scale = style.match(/scale\(([-0-9.]+)/)
    if (!translate || !scale) throw new Error(`Cannot parse camera: ${style}`)
    return {
      x: Number(translate[1]),
      y: Number(translate[2]),
      zoom: Number(scale[1]),
    }
  })
}

async function loadedImageCount(page: Page) {
  return page
    .locator('.react-flow__node-image img')
    .evaluateAll(
      (images) =>
        images.filter(
          (image) =>
            image instanceof HTMLImageElement &&
            image.complete &&
            image.naturalWidth > 0
        ).length
    )
}

function collectFrameTimes(page: Page) {
  return page.evaluate(
    () =>
      new Promise<number[]>((resolve) => {
        const times: number[] = []
        const tick = () => {
          times.push(performance.now())
          if (
            (window as typeof window & { __stopPanFrames?: boolean })
              .__stopPanFrames
          ) {
            resolve(times)
            return
          }
          requestAnimationFrame(tick)
        }
        requestAnimationFrame(tick)
      })
  )
}

async function panStartPoint(page: Page) {
  return page.locator('.react-flow__pane').evaluate((pane) => {
    const bounds = pane.getBoundingClientRect()
    const startFraction = 0.7
    for (
      let y = bounds.top + bounds.height * 0.2;
      y < bounds.bottom - 80;
      y += 20
    ) {
      for (
        let x = bounds.left + bounds.width * startFraction;
        x < bounds.right - 80;
        x += 20
      ) {
        if (document.elementFromPoint(x, y) === pane) return { x, y }
      }
    }
    throw new Error('No unobstructed canvas point in pan start region')
  })
}
