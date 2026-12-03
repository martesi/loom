import { rm, writeFile } from 'node:fs/promises'
import { expect, test } from './test-fixtures'
import {
  asset,
  assets,
  chooseSelectOption,
  dropAsset,
  enterEdit,
  fixturePath,
  imageNodes,
  openAssetsShelf,
  openFixtureRepo,
} from './test-helpers'

const fixturePng = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=',
  'base64'
)

test('Assets gallery controls and saved views persist and switch from the palette', async ({
  page,
}) => {
  await openFixtureRepo(page, 'inspector-fixtures')
  await asset(page, 'inspect-alpha.png').click()
  const inspector = page.getByLabel('Inspector')
  await inspector.getByLabel('Add tag').fill('portrait')
  await inspector
    .getByRole('button', { name: 'Add to selected assets', exact: true })
    .click()
  await inspector.getByLabel('Prompt').fill('soft studio light')
  await inspector.getByRole('button', { name: 'Save prompt' }).click()

  await page.getByRole('button', { name: 'Gallery view' }).click()
  const gallery = page.getByRole('grid', { name: 'Asset gallery' })
  await expect(gallery.getByRole('gridcell')).toHaveCount(2)
  await expect(
    gallery.getByRole('button', { name: /inspect-alpha.png/ })
  ).toBeVisible()
  const firstCard = gallery.getByRole('button').nth(0)
  const secondCard = gallery.getByRole('button').nth(1)
  const firstBox = await firstCard.boundingBox()
  const secondBox = await secondCard.boundingBox()
  if (!firstBox || !secondBox)
    throw new Error('Gallery cards have no layout box')
  const dx = secondBox.x - firstBox.x
  const dy = secondBox.y - firstBox.y
  const rowKey =
    Math.abs(dx) > Math.abs(dy)
      ? dx > 0
        ? 'ArrowRight'
        : 'ArrowLeft'
      : dy > 0
        ? 'ArrowDown'
        : 'ArrowUp'
  const reverseRowKey = {
    ArrowRight: 'ArrowLeft',
    ArrowLeft: 'ArrowRight',
    ArrowDown: 'ArrowUp',
    ArrowUp: 'ArrowDown',
  }[rowKey]
  await firstCard.focus()
  await page.keyboard.press(rowKey)
  await expect(secondCard).toBeFocused()
  await page.keyboard.press(reverseRowKey)
  await expect(firstCard).toBeFocused()
  await page.mouse.move(0, 0)
  await page.getByRole('button', { name: 'Gallery view' }).hover()
  await expect(page.getByTestId('base-tooltip-popup')).toContainText(
    'Gallery view'
  )
  await expect(page.getByText('Size 2')).toBeVisible()
  await page.getByRole('button', { name: 'Larger gallery cards' }).click()
  await expect(page.getByText('Size 3')).toBeVisible()
  await chooseSelectOption(page, 'Image fit', 'Fit')
  await page.getByLabel('Tags').check()
  await page.getByRole('checkbox', { name: 'Prompt' }).check()
  await expect(gallery.getByText('portrait')).toBeVisible()
  await expect(gallery.getByText('soft studio light')).toBeVisible()
  await expect(gallery.getByText('1 × 1').first()).toBeVisible()
  await gallery
    .getByRole('button', { name: /inspect-alpha.png/ })
    .click({ button: 'right' })
  await expect(
    page.getByRole('menu').getByRole('menuitem', { name: 'Compress…' })
  ).toBeVisible()
  await expect(
    page.getByRole('menu').getByRole('menuitem', { name: 'Show in Folders' })
  ).toBeVisible()
  await page.keyboard.press('Escape')

  await page.getByRole('button', { name: /^Filters/ }).click()
  await chooseSelectOption(page, 'Tag filter', 'portrait')
  await page.getByLabel('Saved view name').fill('Portrait references')
  await page.getByRole('button', { name: 'Save view' }).click()
  const savedViews = page.getByRole('combobox', { name: 'Saved asset view' })
  await savedViews.click()
  await expect(
    page.getByRole('option', { name: 'Portrait references' })
  ).toHaveCount(1)
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'List view' }).click()
  await chooseSelectOption(page, 'Sort assets', 'Name A to Z')
  await expect(page.getByLabel('Saved view name')).toHaveValue(
    'Portrait references'
  )
  await page.getByLabel('Saved view name').fill('Portraits')
  await page.getByRole('button', { name: 'Save changes' }).click()
  await savedViews.click()
  await expect(page.getByRole('option', { name: 'Portraits' })).toHaveCount(1)
  await page.keyboard.press('Escape')
  await expect(page.getByLabel('Saved view name')).toHaveValue('Portraits')

  await page.reload()
  await expect(page.getByRole('heading', { name: 'Canvas' })).toBeVisible()
  await openAssetsShelf(page)
  const restoredViews = page.getByRole('combobox', { name: 'Saved asset view' })
  await chooseSelectOption(page, 'Saved asset view', 'Portraits')
  await expect(page.getByRole('button', { name: 'List view' })).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await expect(
    page.getByRole('combobox', { name: 'Sort assets' })
  ).toContainText('Name A to Z')
  await expect(
    page.getByRole('listbox', { name: 'Assets' }).getByRole('option')
  ).toHaveCount(1)

  await page
    .locator('.react-flow__pane')
    .click({ position: { x: 500, y: 400 } })
  await page.keyboard.press('ControlOrMeta+k')
  const search = page.getByRole('combobox', { name: 'Search commands' })
  await search.fill('Show Assets gallery')
  const galleryCommand = page.getByRole('option', {
    name: /Show Assets gallery/,
  })
  await expect(galleryCommand.locator('kbd')).toHaveCount(3)
  await page.keyboard.press('Enter')
  await expect(page.getByRole('grid', { name: 'Asset gallery' })).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Gallery view' })
  ).toHaveAttribute('aria-pressed', 'true')

  await page.getByRole('button', { name: 'Delete saved view' }).click()
  await expect(
    restoredViews.getByRole('option', { name: 'Portraits' })
  ).toHaveCount(0)
  await expect(page.getByRole('status')).toContainText('View saved')
})

test('gallery vertical navigation moves between rows with unequal card heights', async ({
  page,
}) => {
  await openFixtureRepo(page, 'gallery-keyboard-fixtures')
  await page.getByRole('button', { name: 'Gallery view' }).click()
  await page.getByRole('button', { name: 'Smaller gallery cards' }).click()

  const gallery = page.getByRole('grid', { name: 'Asset gallery' })
  const firstRow = gallery.getByRole('row').first()
  const firstCard = firstRow.getByRole('button').first()
  await firstCard.click()

  const inspector = page.getByLabel('Inspector')
  await inspector.getByLabel('Add tag').fill('keyboard-height')
  await inspector
    .getByRole('button', { name: 'Add to selected assets', exact: true })
    .click()
  await inspector
    .getByLabel('Prompt')
    .fill('A prompt that adds height to this card')
  await inspector.getByRole('button', { name: 'Save prompt' }).click()

  await page.getByRole('checkbox', { name: 'Tags' }).check()
  await page.getByRole('checkbox', { name: 'Prompt' }).check()
  await expect(gallery.getByRole('row').nth(1)).toBeVisible()
  const firstRowCards = firstRow.getByRole('button')
  expect(await firstRowCards.count()).toBeGreaterThan(1)
  const heights = await firstRowCards.evaluateAll((cards) =>
    cards.map((card) => card.getBoundingClientRect().height)
  )
  expect(Math.max(...heights)).toBeGreaterThan(Math.min(...heights))

  const shortestIndex = heights.indexOf(Math.min(...heights))
  await firstRowCards.nth(shortestIndex).focus()
  await page.keyboard.press('ArrowDown')
  await expect(
    gallery.getByRole('row').nth(1).locator('[data-gallery-card]:focus')
  ).toHaveCount(1)
})

test('asset selection survives view switches and multi-row drag transfers selection to Canvas', async ({
  page,
}) => {
  await openFixtureRepo(page, 'library-selection-fixtures')
  await enterEdit(page)
  const list = page.getByRole('listbox', { name: 'Assets' })
  const selectedAssets = page
    .getByRole('listbox', { name: 'Assets' })
    .locator('[aria-selected=true]')

  await expect(list.getByRole('checkbox')).toHaveCount(0)
  await asset(page, 'root-alpha.png').click()
  await asset(page, 'root-beta.png').click({ modifiers: ['Control'] })
  await expect(selectedAssets).toHaveCount(2)
  await expect(
    page.getByText('2 assets selected', { exact: true })
  ).toBeVisible()

  await page.getByRole('button', { name: 'Folders', exact: true }).click()
  await expect(selectedAssets).toHaveCount(2)
  await page.getByRole('button', { name: 'All Assets', exact: true }).click()
  await expect(selectedAssets).toHaveCount(2)

  await asset(page, 'root-alpha.png').dragTo(
    page.locator('.react-flow__pane'),
    {
      targetPosition: { x: 500, y: 160 },
    }
  )
  await expect(imageNodes(page)).toHaveCount(4)
  await expect(selectedAssets).toHaveCount(0)
  await expect(page.locator('.react-flow__node.selected')).toHaveCount(2)

  await dropAsset(page, 'root-alpha.png', { x: 480, y: 220 })
  await expect(imageNodes(page)).toHaveCount(4)
})

test('inspector edits metadata and library filters follow tag/archive/trash state', async ({
  page,
}) => {
  await openFixtureRepo(page, 'inspector-fixtures')
  await asset(page, 'inspect-alpha.png').click()
  await expect(
    page.getByLabel('Inspector').getByText('inspect-alpha.png', { exact: true })
  ).toBeVisible()
  const inspector = page.getByLabel('Inspector')
  await page.getByRole('button', { name: /^Filters/ }).click()

  await inspector.getByLabel('Add tag').fill('portrait')
  await inspector
    .getByRole('button', { name: 'Add to selected assets', exact: true })
    .click()
  await expect(inspector.getByLabel('Tag summary')).toContainText(
    'portrait — All selected assets'
  )

  await inspector.getByLabel('Prompt').fill('soft studio light')
  await inspector.getByRole('button', { name: 'Save prompt' }).click()
  await expect(inspector.getByLabel('Prompt')).toHaveValue('soft studio light')

  await inspector.getByLabel('File path').fill('renamed-alpha.png')
  await inspector
    .getByRole('button', { name: 'Move or rename', exact: true })
    .click()
  await expect(asset(page, 'renamed-alpha.png')).toBeVisible()
  await expect(asset(page, 'inspect-alpha.png')).toHaveCount(0)

  await chooseSelectOption(page, 'Tag filter', 'portrait')
  await expect(assets(page)).toHaveCount(1)
  await expect(asset(page, 'renamed-alpha.png')).toBeVisible()
  await page.getByRole('button', { name: 'Clear tag filter' }).click()

  await page.getByRole('button', { name: 'Archive' }).click()
  await expect(asset(page, 'renamed-alpha.png')).toBeVisible()
  await chooseSelectOption(page, 'Asset state', 'active')
  await expect(asset(page, 'renamed-alpha.png')).toHaveCount(0)
  await chooseSelectOption(page, 'Asset state', 'archived')
  await expect(asset(page, 'renamed-alpha.png')).toBeVisible()

  await asset(page, 'renamed-alpha.png').click()
  await page.getByRole('button', { name: 'Unarchive' }).click()
  await page.getByRole('button', { name: 'Clear asset state filter' }).click()
  await expect(asset(page, 'renamed-alpha.png')).toBeVisible()

  await asset(page, 'renamed-alpha.png').click()
  await inspector.getByRole('button', { name: 'Move to trash' }).click()
  const trashDialog = page.getByRole('dialog', {
    name: 'Move 1 asset to trash?',
  })
  await expect(trashDialog).toBeVisible()
  await trashDialog.getByRole('button', { name: 'Move to trash' }).click()
  await expect(asset(page, 'renamed-alpha.png')).toBeVisible()
  await openAssetsShelf(page)
  await chooseSelectOption(page, 'Asset state', 'trashed')
  await expect(asset(page, 'renamed-alpha.png')).toBeVisible()

  await asset(page, 'renamed-alpha.png').click()
  await page.getByRole('button', { name: 'Restore from trash' }).click()
  await page.getByRole('button', { name: 'Clear asset state filter' }).click()
  await expect(asset(page, 'renamed-alpha.png')).toBeVisible()
})

test('rescan discovers new files and exposes missing files', async ({
  page,
}) => {
  await openFixtureRepo(page, 'rescan-fixtures')
  await expect(asset(page, 'rescan-alpha.png')).toBeVisible()

  const addedPath = await fixturePath('rescan-fixtures', 'rescan-added.png')
  await writeFile(addedPath, fixturePng)
  await page.getByTestId('repository-actions').click()
  await expect(
    page
      .getByRole('menu', { name: 'Repository actions' })
      .getByRole('menuitem', {
        name: 'Rescan repository',
      })
  ).toHaveCount(0)
  await page.keyboard.press('Escape')
  await page.getByTestId('open-command-palette').click()
  const search = page.getByRole('combobox', { name: 'Search commands' })
  await search.fill('Rescan repository')
  await expect(
    page.getByRole('option', { name: /Rescan repository/ })
  ).toBeVisible()
  await page.getByRole('option', { name: /Rescan repository/ }).click()
  await expect(asset(page, 'rescan-added.png')).toBeVisible()

  await enterEdit(page)
  await dropAsset(page, 'rescan-alpha.png', { x: 100, y: 100 })
  await rm(await fixturePath('rescan-fixtures', 'rescan-alpha.png'))
  await page.getByTestId('open-command-palette').click()
  await page
    .getByRole('combobox', { name: 'Search commands' })
    .fill('Rescan repository')
  await page.getByRole('option', { name: /Rescan repository/ }).click()
  await openAssetsShelf(page)
  await page.getByRole('button', { name: /^Filters/ }).click()
  await chooseSelectOption(page, 'Asset state', 'missing')
  await expect(asset(page, 'rescan-alpha.png')).toBeVisible()
  await page.getByTestId('open-command-palette').click()
  await page
    .getByRole('combobox', { name: 'Search commands' })
    .fill('@rescan-alpha')
  await page.getByRole('option', { name: /rescan-alpha\.png/ }).click()
  await expect(
    page.getByRole('img', { name: 'File not found on disk' })
  ).toBeVisible()
})

test('show in folders reveals the selected asset location', async ({
  page,
}) => {
  await openFixtureRepo(page, 'folders-fixtures')
  await asset(page, 'folder-delta.png').click()
  await page.getByRole('button', { name: 'Show in Folders' }).click()

  await expect(
    page.getByRole('button', { name: 'Folders', exact: true })
  ).toHaveAttribute('aria-pressed', 'true')
  await expect(asset(page, 'folder-delta.png')).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Repository', exact: true })
  ).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'nested', exact: true })
  ).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'deeper', exact: true })
  ).toBeVisible()
})

test('Assets list thumbnails stay fixed when filenames truncate', async ({
  page,
}, testInfo) => {
  await openFixtureRepo(page, 'library-fixtures')
  await page.setViewportSize({ width: 680, height: 800 })
  const fileName = `${'long-filename-'.repeat(12)}.png`
  await writeFile(await fixturePath('library-fixtures', fileName), fixturePng)
  await page.getByTestId('open-command-palette').click()
  await page
    .getByRole('combobox', { name: 'Search commands' })
    .fill('Rescan repository')
  await page.getByRole('option', { name: /Rescan repository/ }).click()

  const row = asset(page, fileName)
  const thumbnail = row.locator('img')
  await expect(thumbnail).toBeVisible()
  await expect
    .poll(async () => {
      const box = await thumbnail.boundingBox()
      return box ? [box.width, box.height] : []
    })
    .toEqual([36, 36])
  const text = row.locator('span.truncate')
  await expect
    .poll(() =>
      text.evaluate((element) => element.scrollWidth > element.clientWidth)
    )
    .toBe(true)
  await expect
    .poll(() =>
      page
        .getByRole('listbox', { name: 'Assets' })
        .evaluate((element) => element.scrollWidth <= element.clientWidth)
    )
    .toBe(true)
  await testInfo.attach('assets-list-thumbnail-layout', {
    body: await page.screenshot(),
    contentType: 'image/png',
  })
})
