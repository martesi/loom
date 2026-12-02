import { unlink } from 'node:fs/promises'
import path from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import { expect, test } from './test-fixtures'
import {
  asset,
  assets,
  chooseSelectOption,
  enterEdit,
  fixturePath,
  imageNodes,
  openAssetsShelf,
  openFixtureRepo,
} from './test-helpers'

const expectedMenuItems = [
  'Show in Folders',
  'Copy original media',
  'Archive',
  'Trash selected Assets',
  'Permanently purge selected assets',
]

const excludedMenuItems = [
  'Copy converted media',
  'Show commands',
  'Move or rename file path',
  'Add tag',
  'Save prompt',
  'Find in Assets',
  'Undo',
  'Redo',
  'Paste media',
  'Rescan repository',
]

function readImageArchived(dbPath: string, imageId: number) {
  const db = new DatabaseSync(dbPath, { readOnly: true, timeout: 5000 })
  const row = db
    .prepare('SELECT archived FROM images WHERE id = ?')
    .get(imageId) as { archived: number } | undefined
  db.close()
  return row?.archived
}

test('item context menu exposes applicable commands, preserves selection and anchors, and covers all item states', async ({
  page,
  context,
  clipboardAccess,
}, testInfo) => {
  void clipboardAccess
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await openFixtureRepo(page, 'library-fixtures')
  await openAssetsShelf(page)

  const list = page.getByRole('listbox', { name: 'Assets' })
  await expect(assets(page)).toHaveCount(4)
  const rows = await assets(page).evaluateAll((items) =>
    Object.fromEntries(
      items.map((row) => [
        row.textContent?.trim() ?? '',
        Number(row.getAttribute('data-asset-id')),
      ])
    )
  )
  const alphaId = rows['root-alpha.png']
  const betaId = rows['root-beta.png']
  const gammaId = rows['folder-gamma.png']
  const deltaId = rows['folder-delta.png']
  if (!alphaId || !betaId || !gammaId || !deltaId)
    throw new Error('Expected library fixtures')

  // List view: select alpha, right-click unselected gamma, preserve selection & shift anchor
  await list.locator(`[data-asset-id="${alphaId}"]`).click()
  await list.locator(`[data-asset-id="${gammaId}"]`).click({ button: 'right' })
  await expect(list.locator('[aria-selected="true"]')).toHaveCount(1)
  await expect(list.locator(`[data-asset-id="${alphaId}"]`)).toHaveAttribute(
    'aria-selected',
    'true'
  )

  const menu = page.getByRole('menu')
  await expect(menu.getByRole('menuitem', { name: 'Compress…' })).toBeVisible()
  for (const label of expectedMenuItems) {
    await expect(
      menu.getByRole('menuitem', { name: label, exact: true })
    ).toBeVisible()
  }
  for (const label of excludedMenuItems) {
    await expect(
      menu.getByRole('menuitem', { name: label, exact: true })
    ).toHaveCount(0)
  }
  await testInfo.attach('asset-item-context-menu', {
    body: await page.screenshot(),
    contentType: 'image/png',
  })

  // Focus starts on first menu action and supports Arrow/Home/End navigation
  await expect(menu.getByRole('menuitem', { name: 'Compress…' })).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(
    menu.getByRole('menuitem', { name: 'Show in Folders' })
  ).toBeFocused()
  await page.keyboard.press('End')
  await expect(menu.getByRole('menuitem', { name: 'Archive' })).toBeFocused()
  await page.keyboard.press('Home')
  await expect(menu.getByRole('menuitem', { name: 'Compress…' })).toBeFocused()

  // Outside secondary click inside Assets header dismisses menu without losing selection
  await page.getByText('1 selected', { exact: true }).click({ button: 'right' })
  await expect(menu).toHaveCount(0)
  await expect(list.locator(`[data-asset-id="${alphaId}"]`)).toHaveAttribute(
    'aria-selected',
    'true'
  )

  // Tab moves forward to the Assets drawer resize handle; Shift+Tab moves backward into the asset list
  await list.locator(`[data-asset-id="${gammaId}"]`).click({ button: 'right' })
  await expect(menu).toBeVisible()
  await page.keyboard.press('Tab')
  await expect(menu).toHaveCount(0)
  await expect(
    page.locator('aside[aria-label="Assets"]').getByRole('separator')
  ).toBeFocused()

  await list.locator(`[data-asset-id="${gammaId}"]`).click({ button: 'right' })
  await expect(menu).toBeVisible()
  await page.keyboard.press('Shift+Tab')
  await expect(menu).toHaveCount(0)
  await expect(list.locator(`[data-asset-id="${deltaId}"]`)).toBeFocused()

  // Compress… opens via keyboard Enter, traps focus while tabbing, closes on Escape, and preserves selection
  await list.locator(`[data-asset-id="${gammaId}"]`).click({ button: 'right' })
  await page.keyboard.press('Enter')
  const compression = page.getByRole('dialog', { name: 'Compress images' })
  await expect(compression).toContainText('1 asset selected')
  await expect
    .poll(() =>
      compression.evaluate((dialog) => dialog.contains(document.activeElement))
    )
    .toBe(true)
  for (let step = 0; step < 8; step++) {
    await page.keyboard.press('Tab')
    await expect
      .poll(() =>
        compression.evaluate((dialog) =>
          dialog.contains(document.activeElement)
        )
      )
      .toBe(true)
  }
  await page.keyboard.press('Shift+Tab')
  await expect
    .poll(() =>
      compression.evaluate((dialog) => dialog.contains(document.activeElement))
    )
    .toBe(true)
  await page.keyboard.press('Escape')
  await expect(compression).toHaveCount(0)
  await expect(list.locator(`[data-asset-id="${gammaId}"]`)).toBeFocused()

  await list
    .locator(`[data-asset-id="${betaId}"]`)
    .click({ modifiers: ['Shift'] })
  expect(
    await list
      .locator('[aria-selected="true"]')
      .evaluateAll((selected) =>
        selected.map((row) => Number(row.getAttribute('data-asset-id'))).sort()
      )
  ).toEqual([alphaId, betaId].sort())

  // Batch Compress… on an already-selected item targets the active selection and restores focus
  await list.locator(`[data-asset-id="${betaId}"]`).click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Compress…' }).click()
  await expect(compression).toContainText('2 assets selected')
  await compression
    .getByRole('button', { name: 'Compress', exact: true })
    .click()
  await expect(compression.getByRole('status')).toHaveText('2 compressed')
  await compression.getByRole('button', { name: 'Close operation' }).click()
  await expect(compression).toHaveCount(0)
  await expect(list.locator(`[data-asset-id="${betaId}"]`)).toBeFocused()
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()

  // Gallery view: preserve single selection and shift-range anchor
  await page.getByRole('button', { name: 'Gallery view' }).click()
  const gallery = page.getByRole('grid', { name: 'Asset gallery' })
  await gallery.locator(`[data-asset-id="${alphaId}"]`).click()
  await gallery
    .locator(`[data-asset-id="${gammaId}"]`)
    .click({ button: 'right' })
  await expect(gallery.locator('[aria-selected="true"]')).toHaveCount(1)
  await expect(gallery.locator(`[data-asset-id="${alphaId}"]`)).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await page.keyboard.press('Escape')
  await expect(menu).toHaveCount(0)
  await gallery
    .locator(`[data-asset-id="${betaId}"]`)
    .click({ modifiers: ['Shift'] })
  expect(
    await gallery
      .locator('[aria-selected="true"]')
      .evaluateAll((cells) =>
        cells
          .map((cell) =>
            Number(
              cell
                .querySelector('[data-asset-id]')
                ?.getAttribute('data-asset-id')
            )
          )
          .sort()
      )
  ).toEqual([alphaId, betaId].sort())

  await gallery
    .locator(`[data-asset-id="${alphaId}"]`)
    .click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Compress…' }).click()
  await expect(compression).toContainText('2 assets selected')
  await page.keyboard.press('Escape')
  await expect(compression).toHaveCount(0)
  await expect(gallery.locator(`[data-asset-id="${alphaId}"]`)).toBeFocused()
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()

  // Show in Folders targets gamma and preserves [alpha, beta] selection
  await gallery
    .locator(`[data-asset-id="${gammaId}"]`)
    .click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Show in Folders' }).click()
  await expect(
    page.getByRole('button', { name: 'Folders', exact: true })
  ).toHaveAttribute('aria-pressed', 'true')
  await expect(asset(page, 'folder-gamma.png')).toBeVisible()
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()

  // Completing Compress… on an out-of-folder item refreshes Folders without clearing [alpha, beta]
  await asset(page, 'folder-gamma.png').click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Compress…' }).click()
  const folderCompress = page.getByRole('dialog', { name: 'Compress images' })
  await folderCompress
    .getByRole('button', { name: 'Compress', exact: true })
    .click()
  await expect(folderCompress.getByRole('status')).toHaveText('1 compressed')
  await folderCompress.getByRole('button', { name: 'Close operation' }).click()
  await expect(folderCompress).toHaveCount(0)
  await expect(asset(page, 'folder-gamma.png')).toBeVisible()
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()

  // Inline Rename… in Folders preserves [alpha, beta] selection
  await asset(page, 'folder-gamma.png').click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Rename…' }).click()
  const renameDialog = page.getByRole('dialog', { name: 'Rename' })
  await renameDialog.getByLabel('Rename file').fill('renamed-gamma.png')
  await renameDialog
    .getByRole('button', { name: 'Rename', exact: true })
    .click()
  await expect(asset(page, 'renamed-gamma.png')).toBeVisible()
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()
  await asset(page, 'renamed-gamma.png').click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Rename…' }).click()
  await renameDialog.getByLabel('Rename file').fill('folder-gamma.png')
  await renameDialog
    .getByRole('button', { name: 'Rename', exact: true })
    .click()
  await expect(asset(page, 'folder-gamma.png')).toBeVisible()
  await expect(asset(page, 'folder-gamma.png')).toBeFocused()
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()

  // Copy original targets gamma, restores focus, and preserves selection (Copy converted is omitted cleanly)
  await asset(page, 'folder-gamma.png').click({ button: 'right' })
  await expect(
    menu.getByRole('menuitem', { name: 'Copy converted media' })
  ).toHaveCount(0)
  await menu.getByRole('menuitem', { name: 'Copy original media' }).click()
  await expect
    .poll(() => page.evaluate(() => navigator.clipboard.readText()))
    .toContain('folder-gamma.png')
  await expect(asset(page, 'folder-gamma.png')).toBeFocused()
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()

  // Archive & Unarchive on gamma while [alpha, beta] remain selected
  await asset(page, 'folder-gamma.png').click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Archive' }).click()
  await expect(menu).toHaveCount(0)
  const dbPath = `${await fixturePath('library-fixtures')}/.loom/db.sqlite`
  await expect.poll(() => readImageArchived(dbPath, gammaId)).toBe(1)
  await expect(asset(page, 'folder-gamma.png')).toBeFocused()
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()

  await asset(page, 'folder-gamma.png').click({ button: 'right' })
  await expect(
    menu.getByRole('menuitem', { name: 'Archive', exact: true })
  ).toHaveCount(0)
  await menu.getByRole('menuitem', { name: 'Unarchive', exact: true }).click()
  await expect(menu).toHaveCount(0)
  await expect.poll(() => readImageArchived(dbPath, gammaId)).toBe(0)
  await expect(asset(page, 'folder-gamma.png')).toBeFocused()

  // Trash & Restore from trash on gamma while [alpha, beta] remain selected; Escape restores focus
  await asset(page, 'folder-gamma.png').click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Trash selected Assets' }).click()
  const trashDialog = page.getByRole('dialog', {
    name: 'Move 1 asset to trash?',
  })
  await expect(trashDialog).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(trashDialog).toHaveCount(0)
  await expect(asset(page, 'folder-gamma.png')).toBeFocused()
  await asset(page, 'folder-gamma.png').click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Trash selected Assets' }).click()
  await trashDialog.getByRole('button', { name: 'Move to trash' }).click()
  await expect(trashDialog).toHaveCount(0)
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()

  await page.getByRole('button', { name: 'All Assets', exact: true }).click()
  await page.getByRole('button', { name: 'List view' }).click()
  await expect(asset(page, 'folder-gamma.png')).toBeVisible()
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()
  await asset(page, 'folder-gamma.png').click({ button: 'right' })
  await expect(
    menu.getByRole('menuitem', { name: 'Restore from trash' })
  ).toBeVisible()
  await expect(menu.getByRole('menuitem', { name: 'Compress…' })).toHaveCount(0)
  await expect(
    menu.getByRole('menuitem', { name: 'Trash selected Assets' })
  ).toHaveCount(0)
  await menu.getByRole('menuitem', { name: 'Restore from trash' }).click()
  await page.getByRole('button', { name: /^Filters/ }).click()
  await chooseSelectOption(page, 'Asset state', 'active')
  await expect(asset(page, 'folder-gamma.png')).toBeVisible()
  await expect(page.getByText('2 selected', { exact: true })).toBeVisible()

  // Mixed archive batch skips already-archived assets so undo only restores changed ones
  await list.locator(`[data-asset-id="${alphaId}"]`).click()
  await list.locator(`[data-asset-id="${alphaId}"]`).click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Archive', exact: true }).click()
  await expect.poll(() => readImageArchived(dbPath, alphaId)).toBe(1)
  await page.getByRole('button', { name: 'Clear asset state filter' }).click()
  await list.locator(`[data-asset-id="${alphaId}"]`).click()
  await list
    .locator(`[data-asset-id="${betaId}"]`)
    .click({ modifiers: ['Shift'] })
  await list.locator(`[data-asset-id="${betaId}"]`).click({ button: 'right' })
  await menu.getByRole('menuitem', { name: 'Archive', exact: true }).click()
  await expect.poll(() => readImageArchived(dbPath, betaId)).toBe(1)
  await page.keyboard.press('ControlOrMeta+z')
  await expect.poll(() => readImageArchived(dbPath, betaId)).toBe(0)
  expect(readImageArchived(dbPath, alphaId)).toBe(1)
  await page.keyboard.press('ControlOrMeta+z')
  await expect.poll(() => readImageArchived(dbPath, alphaId)).toBe(0)
  await chooseSelectOption(page, 'Asset state', 'active')

  // Missing row availability + Permanently purge on delta (Escape restores focus before confirming)
  await unlink(
    path.join(
      await fixturePath('library-fixtures'),
      'nested',
      'deeper',
      'folder-delta.png'
    )
  )
  await page.keyboard.press('ControlOrMeta+k')
  await page
    .getByRole('combobox', { name: 'Search commands' })
    .fill('Rescan repository')
  await page.getByRole('option', { name: /Rescan repository/ }).click()
  await chooseSelectOption(page, 'Asset state', 'missing')
  await expect(asset(page, 'folder-delta.png')).toBeVisible()
  await asset(page, 'folder-delta.png').click({ button: 'right' })
  await expect(menu.getByRole('menuitem', { name: 'Archive' })).toBeVisible()
  await expect(menu.getByRole('menuitem', { name: 'Compress…' })).toHaveCount(0)
  await expect(
    menu.getByRole('menuitem', { name: 'Copy original media' })
  ).toHaveCount(0)
  await expect(
    menu.getByRole('menuitem', { name: 'Copy converted media' })
  ).toHaveCount(0)
  await menu
    .getByRole('menuitem', { name: 'Permanently purge selected assets' })
    .click()
  const purgeDialog = page.getByRole('dialog', {
    name: 'Permanently delete 1 asset?',
  })
  await expect(purgeDialog).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(purgeDialog).toHaveCount(0)
  await expect(asset(page, 'folder-delta.png')).toBeFocused()
  await asset(page, 'folder-delta.png').click({ button: 'right' })
  await menu
    .getByRole('menuitem', { name: 'Permanently purge selected assets' })
    .click()
  await purgeDialog.getByRole('button', { name: 'Permanently delete' }).click()
  await expect(purgeDialog).toHaveCount(0)
  await expect(asset(page, 'folder-delta.png')).toHaveCount(0)
})

test('preserves unrelated Canvas node selection when using Assets item context commands', async ({
  page,
}) => {
  await openFixtureRepo(page, 'library-fixtures')
  await enterEdit(page)
  await openAssetsShelf(page)

  const node = imageNodes(page).filter({ hasText: 'root-alpha.png' })
  await node.click({ position: { x: 20, y: 20 } })
  await expect(node).toHaveClass(/selected/)

  await asset(page, 'root-beta.png').click({ button: 'right' })
  await page
    .getByRole('menu')
    .getByRole('menuitem', { name: 'Archive' })
    .click()
  await expect(node).toHaveClass(/selected/)

  await page.getByRole('button', { name: 'Folders', exact: true }).click()
  await node.click({ position: { x: 20, y: 20 } })
  await expect(node).toHaveClass(/selected/)
  await asset(page, 'root-beta.png').click({ button: 'right' })
  await page
    .getByRole('menu')
    .getByRole('menuitem', { name: 'Rename…' })
    .click()
  const renameDialog = page.getByRole('dialog', { name: 'Rename' })
  const renameInput = renameDialog.getByLabel('Rename file')
  await renameInput.click()
  await expect(node).toHaveClass(/selected/)
  await renameInput.fill('renamed-beta.png')
  await renameDialog
    .getByRole('button', { name: 'Rename', exact: true })
    .click()
  await expect(asset(page, 'renamed-beta.png')).toBeVisible()
  await expect(node).toHaveClass(/selected/)
})
