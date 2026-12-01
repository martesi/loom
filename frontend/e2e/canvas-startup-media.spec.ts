import { copyFile, mkdir, readFile, readdir, stat } from 'node:fs/promises'
import path from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import type { Page, TestInfo } from '@playwright/test'
import { getViewportForBounds } from '@xyflow/react'
import { runtimeMethodID } from './bindings'
import { expect, test } from './test-fixtures'
import { fixturePath, openFixtureRepo } from './test-helpers'

const getViewportID = runtimeMethodID('imageservice.ts', 'GetViewport')
let initiators: unknown[] = []

test.afterEach(async ({ page }, testInfo: TestInfo) => {
  await testInfo.attach('media-initiators.json', {
    body: JSON.stringify(initiators, null, 2),
    contentType: 'application/json',
  })
  const surfaces = await page.evaluate(
    () => (window as Window & { mediaSurfaces?: unknown[] }).mediaSurfaces ?? []
  )
  await testInfo.attach('media-surfaces.json', {
    body: JSON.stringify(surfaces, null, 2),
    contentType: 'application/json',
  })
})

test('restores the saved Edit camera before requesting distant canvas media', async ({
  page,
}) => {
  const repo = await fixturePath('rescan-fixtures')
  await seedPlacedImages(repo)
  const requests = await captureMedia(page)
  await delayViewport(page)
  await openFixtureRepo(page, 'rescan-fixtures', { drawers: 'closed' })
  await expect(page.getByTestId('canvas-mode-edit')).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await expect(page.locator('.react-flow__viewport')).toHaveAttribute(
    'style',
    /translate\(-4700px, 100px\) scale\(1\)/
  )
  await expect(page.locator('aside[aria-label="Assets"]')).toHaveAttribute(
    'data-state',
    'closed'
  )
  await expect(page.locator('aside[aria-label="Inspector"]')).toHaveAttribute(
    'data-state',
    'closed'
  )
  await expect
    .poll(() =>
      requests.some((url) => /\/(thumb|preview)\/[^/]+\/1$/.test(url))
    )
    .toBe(true)
  await page.waitForTimeout(500)
  await expect
    .poll(() => requests.some((url) => /\/preview\/[^/]+\/1$/.test(url)))
    .toBe(true)
  expect(
    requests.filter((url) => /\/(thumb|preview|full)\/[^/]+\/2$/.test(url))
  ).toEqual([])
  expect(requests.filter((url) => url.includes('/full/'))).toEqual([])

  await page.reload()
  await expect(page.getByTestId('canvas-mode-edit')).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await expect(page.locator('.react-flow__viewport')).toHaveAttribute(
    'style',
    /translate\(-4700px, 100px\) scale\(1\)/
  )
  await page.waitForTimeout(500)
  expect(
    requests.filter((url) => /\/(thumb|preview|full)\/[^/]+\/2$/.test(url))
  ).toEqual([])

  await panToOrigin(page)
  await expect
    .poll(() =>
      requests.some((url) => /\/(thumb|preview)\/[^/]+\/2$/.test(url))
    )
    .toBe(true)
})

test('saved View mode keeps loose images hidden until Assets opens, including reload', async ({
  page,
}) => {
  const repo = await fixturePath('rescan-fixtures')
  await seedPlacedImages(repo, 'view')
  const requests = await captureMedia(page)
  await delayViewport(page)
  await openFixtureRepo(page, 'rescan-fixtures', { drawers: 'closed' })
  const view = page.getByTestId('canvas-mode-view')
  await expect(view).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('aside[aria-label="Assets"]')).toHaveAttribute(
    'data-state',
    'closed'
  )
  await expect(page.locator('aside[aria-label="Inspector"]')).toHaveAttribute(
    'data-state',
    'closed'
  )
  await expect
    .poll(() =>
      requests.some((url) => /\/(thumb|preview)\/[^/]+\/1$/.test(url))
    )
    .toBe(true)
  await page.waitForTimeout(500)
  await expect
    .poll(() => requests.some((url) => /\/preview\/[^/]+\/1$/.test(url)))
    .toBe(true)
  expect(
    requests.filter((url) =>
      /\/(thumb|preview|full)\/[^/]+\/(2|4|5)$/.test(url)
    )
  ).toEqual([])
  expect(requests.filter((url) => url.includes('/full/'))).toEqual([])
  await page.reload()
  await expect(view).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('.react-flow__viewport')).toHaveAttribute(
    'style',
    /translate\(-4700px, 100px\) scale\(1\)/
  )
  await page.waitForTimeout(500)
  expect(
    requests.filter((url) =>
      /\/(thumb|preview|full)\/[^/]+\/(2|4|5)$/.test(url)
    )
  ).toEqual([])
  await panToOrigin(page)
  await expect
    .poll(() =>
      requests.some((url) => /\/(thumb|preview)\/[^/]+\/4$/.test(url))
    )
    .toBe(true)
  expect(
    requests.filter((url) => /\/(thumb|preview|full)\/[^/]+\/2$/.test(url))
  ).toEqual([])
  await page.getByTestId('toggle-assets-shelf').click()
  await page
    .getByRole('option', { name: /rescan-added-001\.png/ })
    .scrollIntoViewIfNeeded()
  await expect
    .poll(() => requests.some((url) => /\/thumb\/[^/]+\/2$/.test(url)))
    .toBe(true)
})

test('first open without a saved camera does not request loose View assets', async ({
  page,
}) => {
  await seedPlacedImages(await fixturePath('rescan-fixtures'), 'view', false)
  const requests = await captureMedia(page)
  await delayViewport(page)
  await openFixtureRepo(page, 'rescan-fixtures', { drawers: 'closed' })
  await expect(page.getByTestId('canvas-mode-view')).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  // Only linked IDs 1, 3, 4 and 5 belong to View. Loose nodes extend far
  // beyond x=5680 and must not influence the first-open fit.
  const expectedFit = getViewportForBounds(
    { x: 0, y: 100, width: 5680, height: 240 },
    1280,
    800,
    0.05,
    1,
    0.2
  )
  const rounded = (value: number) => Math.round(value * 1000) / 1000
  await expect
    .poll(async () => {
      const transform = await page
        .locator('.react-flow__viewport')
        .getAttribute('style')
      const values = transform?.match(
        /translate\(([-\d.]+)px,\s*([-\d.]+)px\) scale\(([-\d.]+)\)/
      )
      return values
        ? values.slice(1).map((value) => rounded(Number(value)))
        : []
    })
    .toEqual([
      rounded(expectedFit.x),
      rounded(expectedFit.y),
      rounded(expectedFit.zoom),
    ])
  await expect(page.locator('.react-flow__node[data-id="1"]')).toBeVisible()
  await page.waitForTimeout(500)
  expect(
    requests.filter((url) => /\/(thumb|preview|full)\/[^/]+\/2$/.test(url))
  ).toEqual([])
  expect(requests.filter((url) => url.includes('/full/'))).toEqual([])
})

test('a startup pan wins over the delayed saved camera and releases media after the gesture', async ({
  page,
}) => {
  const repo = await fixturePath('rescan-fixtures')
  await seedPlacedImages(repo)
  const db = new DatabaseSync(path.join(repo, '.loom', 'db.sqlite'))
  db.prepare('UPDATE images SET canvas_x = -1000 WHERE id = 1').run()
  db.close()
  const requests = await captureMedia(page)
  let releaseViewport!: () => void
  const viewportGate = new Promise<void>((resolve) => {
    releaseViewport = resolve
  })
  let viewportReceived!: () => void
  const viewportPending = new Promise<void>((resolve) => {
    viewportReceived = resolve
  })
  await page.route('**/wails/runtime', async (route) => {
    if (!route.request().postData()?.includes(`"methodID":${getViewportID}`))
      return route.continue()
    const response = await route.fetch()
    viewportReceived()
    await viewportGate
    await route.fulfill({ response })
  })
  await openFixtureRepo(page, 'rescan-fixtures', { drawers: 'closed' })
  await viewportPending
  await expect(page.locator('.react-flow')).toHaveAttribute(
    'data-total-image-nodes',
    '80'
  )
  await page.mouse.move(100, 500)
  await page.mouse.down({ button: 'middle' })
  await page.mouse.move(1100, 500, { steps: 8 })
  await page.mouse.up({ button: 'middle' })
  await page.mouse.move(100, 500)
  await page.mouse.down({ button: 'middle' })
  await page.mouse.move(700, 500, { steps: 8 })
  const viewport = page.locator('.react-flow__viewport')
  const duringGesture = await viewport.getAttribute('style')
  expect(duringGesture).toMatch(/translate\(1600px, 0px\) scale\(1\)/)
  const viewportResponse = page.waitForResponse(
    (response) =>
      response.url().endsWith('/wails/runtime') &&
      response.request().postData()?.includes(`"methodID":${getViewportID}`) ===
        true
  )
  releaseViewport()
  await viewportResponse
  await expect(page.getByTestId('canvas-mode-edit')).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await page.waitForTimeout(300)
  expect(requests).toEqual([])
  await expect(viewport).toHaveAttribute('style', duringGesture ?? '')
  await page.mouse.up({ button: 'middle' })
  await expect
    .poll(() => requests.some((url) => /\/thumb\/[^/]+\/1$/.test(url)))
    .toBe(true)
  await expect
    .poll(() => requests.some((url) => /\/preview\/[^/]+\/1$/.test(url)))
    .toBe(true)
  await page.waitForTimeout(500)
  await expect(viewport).toHaveAttribute('style', duringGesture ?? '')
  expect(
    requests.filter((url) =>
      /\/(thumb|preview|full)\/[^/]+\/(2|4|5)$/.test(url)
    )
  ).toEqual([])
  expect(requests.filter((url) => url.includes('/full/'))).toEqual([])
})

test('switching to a recent repository does not request distant assets', async ({
  page,
  context,
}, testInfo) => {
  const repo = await fixturePath('rescan-fixtures')
  await seedPlacedImages(repo)
  await captureMedia(page)
  await delayViewport(page)
  await openFixtureRepo(page, 'rescan-fixtures', { drawers: 'closed' })
  await openFixtureRepo(page, 'switch-a-fixtures', { drawers: 'closed' })
  const switchedRequests: string[] = []
  const token = Buffer.from(repo).toString('base64url')
  context.on('request', (request) => {
    const url = new URL(request.url())
    if (
      url.pathname.includes(`/loom-asset/`) &&
      url.pathname.includes(`/${token}/`)
    )
      switchedRequests.push(url.pathname)
  })
  await page.getByRole('combobox', { name: 'Switch repository' }).click()
  const newPagePromise = context.waitForEvent('page')
  await page.getByRole('option', { name: 'rescan-fixtures' }).click()
  const switched = await newPagePromise
  await expect(switched.getByTestId('canvas-mode-edit')).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await expect(switched.locator('aside[aria-label="Assets"]')).toHaveAttribute(
    'data-state',
    'closed'
  )
  await expect(
    switched.locator('aside[aria-label="Inspector"]')
  ).toHaveAttribute('data-state', 'closed')
  await expect
    .poll(() =>
      switchedRequests.some((url) => /\/(thumb|preview)\/[^/]+\/1$/.test(url))
    )
    .toBe(true)
  await switched.waitForTimeout(500)
  await testInfo.attach('switch-media-requests.json', {
    body: JSON.stringify(switchedRequests, null, 2),
    contentType: 'application/json',
  })
  expect(
    switchedRequests.filter((url) =>
      /\/(thumb|preview|full)\/[^/]+\/2$/.test(url)
    )
  ).toEqual([])
  expect(switchedRequests.filter((url) => url.includes('/full/'))).toEqual([])
})

async function panToOrigin(page: Page) {
  for (let i = 0; i < 5; i++) {
    await page.mouse.move(100, 500)
    await page.mouse.down({ button: 'middle' })
    await page.mouse.move(1100, 500, { steps: 10 })
    await page.mouse.up({ button: 'middle' })
  }
}

async function captureMedia(page: Page) {
  const requests: string[] = []
  initiators = []
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('Network.enable')
  await page.addInitScript(() => {
    const records: unknown[] = []
    ;(window as Window & { mediaSurfaces?: unknown[] }).mediaSurfaces = records
    const seen = new WeakSet<HTMLImageElement>()
    new MutationObserver(() => {
      for (const image of document.querySelectorAll<HTMLImageElement>(
        'img[src*="/loom-asset/"]'
      )) {
        if (seen.has(image)) continue
        seen.add(image)
        records.push({
          time: Date.now(),
          src: image.src,
          surface: image.closest('.react-flow__node')
            ? 'canvas'
            : (image.closest('aside')?.getAttribute('aria-label') ?? 'other'),
          node: image.closest('.react-flow__node')?.getAttribute('data-id'),
          viewport: (
            document.querySelector(
              '.react-flow__viewport'
            ) as HTMLElement | null
          )?.style.transform,
          mode: document
            .querySelector('[data-testid="canvas-mode-edit"]')
            ?.getAttribute('aria-pressed'),
        })
      }
    }).observe(document, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ['src'],
    })
  })
  cdp.on('Network.requestWillBeSent', (event) => {
    if (/\/loom-asset\/(thumb|preview|full)\//.test(event.request.url))
      initiators.push({
        url: event.request.url,
        timestamp: event.timestamp,
        wallTime: event.wallTime,
        type: event.type,
        initiator: event.initiator,
      })
  })
  page.on('request', (request) => {
    if (/\/loom-asset\/(thumb|preview|full)\//.test(request.url()))
      requests.push(new URL(request.url()).pathname)
  })
  return requests
}

async function delayViewport(page: Page) {
  // Delay the real viewport response so the board metadata can arrive first.
  await page.route('**/wails/runtime', async (route) => {
    if (!route.request().postData()?.includes(`"methodID":${getViewportID}`))
      return route.continue()
    const response = await route.fetch()
    await new Promise((resolve) => setTimeout(resolve, 800))
    await route.fulfill({ response })
  })
}

async function seedPlacedImages(
  repo: string,
  mode: 'view' | 'edit' = 'edit',
  savedViewport = true
) {
  const dir = path.join(repo, '.loom')
  await mkdir(dir, { recursive: true })
  const db = new DatabaseSync(path.join(dir, 'db.sqlite'))
  db.exec('CREATE TABLE schema_migrations (version TEXT PRIMARY KEY)')
  const migrationsDir = path.resolve(
    import.meta.dirname,
    '../../internal/db/migrations'
  )
  for (const name of (await readdir(migrationsDir))
    .filter((name) => name.endsWith('.sql'))
    .sort()) {
    db.exec(await readFile(path.join(migrationsDir, name), 'utf8'))
    db.prepare('INSERT INTO schema_migrations VALUES (?)').run(name)
  }
  const insert = db.prepare(
    'INSERT INTO images(id,file_path,file_size,content_hash,width,height,canvas_x,canvas_y,canvas_w,canvas_h) VALUES (?,?,?,?,2400,1200,?,?,480,240)'
  )
  const names = [
    'rescan-alpha.png',
    ...Array.from(
      { length: 79 },
      (_, i) => `rescan-added-${String(i + 1).padStart(3, '0')}.png`
    ),
  ]
  for (const [index, name] of names.entries()) {
    const file = path.join(repo, name)
    await copyFile(
      await fixturePath('preview-fixtures', 'preview-alpha.png'),
      file
    )
    const info = await stat(file, { bigint: true })
    const x =
      index === 0
        ? 5000
        : index === 1
          ? 0
          : index === 2
            ? 5200
            : index < 5
              ? (index - 3) * 200
              : 10000 + index * 200
    insert.run(
      index + 1,
      file,
      info.size,
      `stat:${info.size}:${info.mtimeNs}`,
      x,
      100
    )
  }
  if (mode === 'view') {
    db.exec(
      'INSERT INTO relationships(source_image_id,derived_image_id) VALUES (1,3),(4,5)'
    )
  }
  if (savedViewport)
    db.prepare("INSERT INTO settings(scope,key,value) VALUES ('repo',?,?)").run(
      'canvas_viewport',
      JSON.stringify({ x: -4700, y: 100, zoom: 1 })
    )
  db.prepare("INSERT INTO settings(scope,key,value) VALUES ('repo',?,?)").run(
    'canvas_mode',
    mode
  )
  db.close()
}
