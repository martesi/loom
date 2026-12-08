import path from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import type { Page } from '@playwright/test'
import { runtimeMethodID, setViewportMethodID } from './bindings'
import { expect, test } from './test-fixtures'
import {
  ctrlDrag,
  enterEdit,
  fixturePath,
  imageNodes,
  openFixtureRepo,
} from './test-helpers'

const projectionCommitMethodID = runtimeMethodID(
  'imageservice.ts',
  'SetGeometryFromDisplayAtRevisionWithSettings'
)

function waitForCameraSave(page: Page) {
  return page.waitForResponse(
    (response) =>
      response.url().endsWith('/wails/runtime') &&
      response
        .request()
        .postData()
        ?.includes(`"methodID":${setViewportMethodID}`) === true
  )
}

async function positions(page: Page) {
  return imageNodes(page).evaluateAll((elements) =>
    elements.map((element) => (element as HTMLElement).style.transform)
  )
}

async function cameraValues(page: Page) {
  return page.locator('.react-flow__viewport').evaluate((element) => {
    const match = (element as HTMLElement).style.transform.match(
      /translate\(([-\d.]+)px,\s*([-\d.]+)px\) scale\(([-\d.]+)\)/
    )
    if (!match) throw new Error('viewport transform is missing')
    return { x: Number(match[1]), y: Number(match[2]), zoom: Number(match[3]) }
  })
}

async function expectViewCentered(page: Page) {
  const pane = await page.locator('.react-flow__pane').boundingBox()
  if (!pane) throw new Error('Canvas pane has no bounds')
  await expect
    .poll(async () => {
      const bounds = await imageNodes(page).evaluateAll((elements) => {
        const rects = elements.map((element) => element.getBoundingClientRect())
        return {
          left: Math.min(...rects.map((rect) => rect.left)),
          right: Math.max(...rects.map((rect) => rect.right)),
          top: Math.min(...rects.map((rect) => rect.top)),
          bottom: Math.max(...rects.map((rect) => rect.bottom)),
        }
      })
      return Math.max(
        Math.abs((bounds.left + bounds.right) / 2 - (pane.x + pane.width / 2)),
        Math.abs((bounds.top + bounds.bottom) / 2 - (pane.y + pane.height / 2))
      )
    })
    .toBeLessThan(1)
}

async function setViewWidth(page: Page, width: string) {
  await page.keyboard.press('ControlOrMeta+,')
  const dialog = page.getByRole('dialog', { name: 'Settings' })
  await dialog.getByRole('button', { name: 'Repository', exact: true }).click()
  const control = dialog.getByRole('combobox', { name: 'View layout width' })
  await control.click()
  const optionName = width || 'Use canvas width'
  await page.getByRole('option', { name: optionName, exact: true }).click()
  await expect(
    dialog.locator('[aria-label="View layout width"]')
  ).toContainText(optionName)
  await page.keyboard.press('Escape')
}

async function arrangeView(page: Page) {
  await page.getByRole('main', { name: 'Canvas' }).focus()
  const camera = waitForCameraSave(page)
  await page.keyboard.press('Shift+A')
  await camera
}

async function arrangeViewWithoutGeometryWrite(page: Page) {
  await page.getByRole('main', { name: 'Canvas' }).focus()
  const camera = waitForCameraSave(page)
  await page.keyboard.press('Shift+A')
  await camera
}

test('View transition commits projection metadata and clears legacy baselines in SQLite', async ({
  page,
}) => {
  const repo = await fixturePath('view-layout-fixtures')
  await openFixtureRepo(page, 'view-layout-fixtures', { drawers: 'closed' })
  await enterEdit(page)
  const dbPath = path.join(repo, '.loom', 'db.sqlite')
  const seed = new DatabaseSync(dbPath)
  const setSetting = seed.prepare(`
    INSERT INTO settings (scope, key, value) VALUES ('repo', ?, ?)
    ON CONFLICT(scope, key) DO UPDATE SET value = excluded.value`)
  for (const [key, value] of Object.entries({
    canvas_mode: 'edit',
    canvas_layout_width: '2400',
    canvas_group_spacing: '240',
    canvas_legacy_view_layout_width: '1800',
    canvas_legacy_group_spacing: '120',
  }))
    setSetting.run(key, value)
  seed.close()

  const edit = page.getByTestId('canvas-mode-edit')
  const view = page.getByTestId('canvas-mode-view')
  await expect(edit).toHaveAttribute('aria-pressed', 'true')
  const committed = page.waitForResponse(
    (response) =>
      response.url().endsWith('/wails/runtime') &&
      response
        .request()
        .postData()
        ?.includes(`"methodID":${projectionCommitMethodID}`) === true
  )
  await view.click()
  await expect(view).toHaveAttribute('aria-pressed', 'true')
  await committed

  const db = new DatabaseSync(dbPath, { readOnly: true, timeout: 5000 })
  const setting = (key: string) =>
    (
      db
        .prepare("SELECT value FROM settings WHERE scope = 'repo' AND key = ?")
        .get(key) as { value: string } | undefined
    )?.value ?? ''
  const committedSettings = Object.fromEntries(
    [
      'canvas_mode',
      'canvas_view_layout_width',
      'canvas_projection_group_spacing',
      'canvas_legacy_view_layout_width',
      'canvas_legacy_group_spacing',
    ].map((key) => [key, setting(key)])
  )
  db.close()
  expect(committedSettings).toEqual({
    canvas_mode: 'view',
    canvas_view_layout_width: '2400',
    canvas_projection_group_spacing: '240',
    canvas_legacy_view_layout_width: '',
    canvas_legacy_group_spacing: '',
  })
})

test('Edit whole-canvas arrange reads group spacing without moving on setting change', async ({
  page,
}) => {
  await openFixtureRepo(page, 'view-layout-fixtures', { drawers: 'closed' })
  await enterEdit(page)
  await expect(imageNodes(page)).toHaveCount(10)
  for (let index = 0; index < 4; index += 2) {
    await ctrlDrag(
      page,
      imageNodes(page).nth(index),
      imageNodes(page).nth(index + 1)
    )
  }
  await expect(page.locator('.react-flow__edge')).toHaveCount(2)
  const arrange = async () => {
    await page.getByRole('main', { name: 'Canvas' }).focus()
    const saved = page.waitForResponse(
      (response) =>
        response.url().endsWith('/wails/runtime') &&
        response
          .request()
          .postData()
          ?.includes(`"methodID":${projectionCommitMethodID}`) === true
    )
    await page.keyboard.press('Shift+A')
    await saved
  }
  const linkedPositions = async () =>
    imageNodes(page).evaluateAll((elements) =>
      elements.slice(0, 4).map((element) => {
        const match = (element as HTMLElement).style.transform.match(
          /translate\(([-\d.]+)px,\s*([-\d.]+)px\)/
        )
        if (!match) throw new Error('Missing node position')
        return Number(match[2])
      })
    )
  await arrange()
  await expect
    .poll(async () => Math.max(...(await linkedPositions())))
    .toBeGreaterThan(0)
  const before = await positions(page)
  const defaultRows = [...new Set(await linkedPositions())].sort(
    (a, b) => a - b
  )
  await page.keyboard.press('ControlOrMeta+,')
  const dialog = page.getByRole('dialog', { name: 'Settings' })
  await dialog.getByRole('button', { name: 'Repository', exact: true }).click()
  await dialog.getByRole('combobox', { name: 'Group spacing' }).click()
  await page.getByRole('option', { name: '60', exact: true }).click()
  await expect(
    dialog.getByRole('combobox', { name: 'Group spacing' })
  ).toContainText('60')
  await page.keyboard.press('Escape')
  expect(await positions(page)).toEqual(before)
  await arrange()
  await expect
    .poll(async () => {
      const rows = [...new Set(await linkedPositions())].sort((a, b) => a - b)
      return defaultRows[1] - defaultRows[0] - (rows[1] - rows[0])
    })
    .toBeCloseTo(60, 2)
})

test('View width changes arrangement, samples on demand, and queues later mode changes', async ({
  page,
}, testInfo) => {
  await openFixtureRepo(page, 'view-layout-fixtures', { drawers: 'closed' })
  await enterEdit(page)
  await expect(imageNodes(page)).toHaveCount(10)
  for (let index = 0; index < 10; index += 2) {
    await ctrlDrag(
      page,
      imageNodes(page).nth(index),
      imageNodes(page).nth(index + 1)
    )
  }
  await expect(page.locator('.react-flow__edge')).toHaveCount(5)
  await page.getByTestId('canvas-mode-view').click()
  await expect(page.getByTestId('canvas-mode-view')).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await expect(imageNodes(page)).toHaveCount(10)

  const initialCamera = await cameraValues(page)

  await setViewWidth(page, '1200')
  await arrangeView(page)
  const narrow = await positions(page)
  const narrowCamera = await cameraValues(page)
  expect(narrowCamera.zoom).toBeCloseTo(initialCamera.zoom, 3)
  await expectViewCentered(page)

  await setViewWidth(page, '2400')
  await arrangeView(page)
  const wide = await positions(page)
  expect(wide).not.toEqual(narrow)
  const wideCamera = await cameraValues(page)
  expect(wideCamera.zoom).toBeCloseTo(narrowCamera.zoom, 3)
  await expectViewCentered(page)
  await arrangeViewWithoutGeometryWrite(page)
  expect(await positions(page)).toEqual(wide)

  await setViewWidth(page, '')
  let release!: () => void
  let started!: () => void
  const gate = new Promise<void>((resolve) => {
    release = resolve
  })
  const pendingWrite = new Promise<void>((resolve) => {
    started = resolve
  })
  let delayed = false
  await page.route('**/wails/runtime', async (route) => {
    if (
      delayed ||
      !route
        .request()
        .postData()
        ?.includes(`"methodID":${projectionCommitMethodID}`)
    ) {
      await route.continue()
      return
    }
    delayed = true
    const response = await route.fetch()
    started()
    await gate
    await route.fulfill({ response })
  })
  await page.getByRole('main', { name: 'Canvas' }).focus()
  await page.keyboard.press('Shift+A')
  await pendingWrite
  const cameraSaved = waitForCameraSave(page)
  await page.getByTestId('canvas-mode-edit').click()
  release()
  await expect(page.getByTestId('canvas-mode-edit')).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await cameraSaved
  await page.unroute('**/wails/runtime')

  await page.getByTestId('canvas-mode-view').click()
  await expect(page.getByTestId('canvas-mode-view')).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await expect(imageNodes(page)).toHaveCount(10)
  await expect(positions(page)).resolves.not.toEqual(wide)
  await expectViewCentered(page)
  await expect
    .poll(() => cameraValues(page))
    .toMatchObject({
      zoom: wideCamera.zoom,
    })
  const resetPositions = await positions(page)
  const currentViewport = page.viewportSize()
  if (!currentViewport) throw new Error('Browser viewport has no size')
  await page.setViewportSize({
    width: currentViewport.width + 160,
    height: currentViewport.height,
  })
  expect(await positions(page)).toEqual(resetPositions)
  await page.setViewportSize(currentViewport)
  await testInfo.attach('view-layout-width', {
    body: await page.screenshot(),
    contentType: 'image/png',
  })
})
