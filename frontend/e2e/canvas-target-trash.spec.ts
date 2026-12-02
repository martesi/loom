import path from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import type { Page } from '@playwright/test'
import { expect, test } from './test-fixtures'
import {
  asset,
  assets,
  imageNodes as canvasNodes,
  dropAsset,
  emptyCanvasPoint,
  enterEdit,
  fixturePath,
  openFixtureRepo as open,
  openAssetsShelf,
} from './test-helpers'

async function drop(page: Page, name: string, x: number, y: number) {
  await dropAsset(page, name, { x, y })
}

async function connectNodes(
  page: Page,
  source: ReturnType<Page['locator']>,
  target: ReturnType<Page['locator']>
) {
  const sourceBox = await source.boundingBox()
  const targetBox = await target.boundingBox()
  if (!sourceBox || !targetBox) throw new Error('Missing canvas node bounds')
  await page.keyboard.down('Control')
  await page.mouse.move(sourceBox.x + 40, sourceBox.y + 40)
  await page.mouse.down()
  await page.mouse.move(targetBox.x + 40, targetBox.y + 40, { steps: 10 })
  await page.mouse.up()
  await page.keyboard.up('Control')
}

async function nodeIds(nodes: ReturnType<typeof canvasNodes>) {
  return nodes.evaluateAll((elements) =>
    elements.map((element) => element.getAttribute('data-id'))
  )
}

function imageNode(page: Page, fileName: string) {
  return canvasNodes(page).filter({ hasText: fileName })
}
function trashedImageNames(repo: string) {
  const db = new DatabaseSync(path.join(repo, '.loom/db.sqlite'), {
    readOnly: true,
  })
  try {
    return db
      .prepare('SELECT file_path FROM images WHERE trashed = 1')
      .all()
      .map(({ file_path }) => path.basename(String(file_path)))
  } finally {
    db.close()
  }
}

test('image context Trash targets one image in View and Edit and supports cancel and undo', async ({
  page,
}) => {
  await open(page, 'canvas-trash-target-fixtures')
  const repo = await fixturePath('canvas-trash-target-fixtures')
  await enterEdit(page)
  await drop(page, 'context-alpha.png', 100, 120)
  await drop(page, 'context-beta.png', 320, 120)
  await drop(page, 'context-gamma.png', 540, 120)
  await drop(page, 'context-delta.png', 760, 120)
  await page.keyboard.press('ControlOrMeta+0')

  const nodes = canvasNodes(page)
  await expect(nodes).toHaveCount(4)
  await connectNodes(
    page,
    imageNode(page, 'context-alpha.png'),
    imageNode(page, 'context-beta.png')
  )
  await connectNodes(
    page,
    imageNode(page, 'context-gamma.png'),
    imageNode(page, 'context-delta.png')
  )
  await expect(page.locator('.react-flow__edge')).toHaveCount(2)
  const originalIds = await nodeIds(nodes)
  const target = imageNode(page, 'context-gamma.png')
  const targetId = await target.getAttribute('data-id')
  if (!targetId) throw new Error('Target image has no canvas identity')

  for (const mode of ['edit', 'view'] as const) {
    if (mode === 'view') {
      await page.getByTestId('canvas-mode-view').click()
      await expect(page.getByTestId('canvas-mode-view')).toHaveAttribute(
        'aria-pressed',
        'true'
      )
      await page.keyboard.press('Escape')
      const empty = await emptyCanvasPoint(page)
      await page.mouse.click(empty.x, empty.y)
    } else {
      await page.keyboard.press('Control+a')
      await expect(page.locator('.react-flow__node.selected')).toHaveCount(4)
    }
    await target.click({ button: 'right' })
    const contextMenu = page.getByRole('menu')
    const trashItem = contextMenu.getByRole('menuitem', {
      name: 'Move to trash',
      exact: true,
    })
    await expect(trashItem).toBeVisible()
    await trashItem.click()
    const cancelDialog = page.getByRole('dialog', {
      name: 'Move 1 asset to trash?',
    })
    await expect(cancelDialog).toBeVisible()
    await cancelDialog.getByRole('button', { name: 'Cancel' }).click()
    await expect(nodes).toHaveCount(4)
    await expect(page.locator('.react-flow__edge')).toHaveCount(2)
    await expect(target).toBeVisible()
    expect(trashedImageNames(repo)).toEqual([])

    await target.click({ button: 'right' })
    await page
      .getByRole('menu')
      .getByRole('menuitem', { name: 'Move to trash', exact: true })
      .click()
    const confirmDialog = page.getByRole('dialog', {
      name: 'Move 1 asset to trash?',
    })
    await expect(confirmDialog).toBeVisible()
    await confirmDialog
      .getByRole('button', { name: 'Move to trash', exact: true })
      .click()
    await expect(nodes).toHaveCount(mode === 'view' ? 2 : 3)
    expect(await nodeIds(nodes)).not.toContain(targetId)
    await expect(page.locator('.react-flow__edge')).toHaveCount(1)
    await expect(imageNode(page, 'context-alpha.png')).toBeVisible()
    await expect(imageNode(page, 'context-beta.png')).toBeVisible()
    await openAssetsShelf(page)
    await expect
      .poll(() => trashedImageNames(repo))
      .toEqual(['context-gamma.png'])
    await expect(asset(page, 'context-delta.png')).toHaveCount(1)
    await page.keyboard.press('ControlOrMeta+z')
    await expect(nodes).toHaveCount(4)
    await expect(target).toBeVisible()
    await expect(page.locator('.react-flow__edge')).toHaveCount(2)
    await expect(assets(page)).toHaveCount(4)
    expect(trashedImageNames(repo)).toEqual([])
    expect(await nodeIds(nodes)).toEqual(originalIds)
  }
})
