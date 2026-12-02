import { rename } from 'node:fs/promises'
import path from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import { expect, test } from './test-fixtures'
import {
  asset,
  assets,
  chooseSelectOption,
  fixturePath,
  openAssetsShelf,
  openFixtureRepo,
} from './test-helpers'

test('shared metadata search respects filters, sorting and palette navigation', async ({
  page,
}) => {
  await openFixtureRepo(page, 'library-fixtures')
  const repo = await fixturePath('library-fixtures')
  const db = new DatabaseSync(path.join(repo, '.loom/db.sqlite'))
  const images = db
    .prepare(
      'SELECT id, file_path FROM images WHERE file_path LIKE ? OR file_path LIKE ? ORDER BY file_path'
    )
    .all('%root-alpha.png', '%root-beta.png') as {
    id: number
    file_path: string
  }[]
  expect(images).toHaveLength(2)
  for (const [i, image] of images.entries()) {
    const renamed = path.join(
      path.dirname(image.file_path),
      `aurora-lighthouse-0000${i}.png`
    )
    await rename(image.file_path, renamed)
    db.prepare('UPDATE images SET file_path = ? WHERE id = ?').run(
      renamed,
      image.id
    )
  }
  const prompt = db
    .prepare(
      "INSERT INTO prompts(prompt_hash,text) VALUES ('asset-search-fixture','cobalt reflections')"
    )
    .run()
  const tag = db.prepare("INSERT INTO tags(name) VALUES ('maritime')").run()
  for (const image of images) {
    db.prepare('UPDATE images SET prompt_id = ? WHERE id = ?').run(
      prompt.lastInsertRowid,
      image.id
    )
    db.prepare('INSERT INTO image_tags(image_id,tag_id) VALUES (?,?)').run(
      image.id,
      tag.lastInsertRowid
    )
  }
  db.prepare('UPDATE images SET archived = 1 WHERE id = ?').run(images[1].id)
  db.close()
  await page.reload()
  await openAssetsShelf(page)
  const search = page.getByRole('textbox', { name: 'Search assets' })
  await search.fill('aurora cobalt maritime')
  await expect(assets(page)).toHaveCount(2)
  await page.getByRole('button', { name: /^Filters/ }).click()
  await page.getByRole('combobox', { name: 'Asset state' }).press('Enter')
  await expect(page.getByRole('option', { name: 'active', exact: true })).toBeVisible()
  await page.keyboard.press('Home')
  await page.keyboard.press('Enter')
  await expect(assets(page)).toHaveCount(1)
  await expect(asset(page, 'aurora-lighthouse-00000.png')).toBeVisible()
  await page
    .getByRole('button', { name: 'Clear asset state filter' })
    .press('Enter')
  await expect(assets(page)).toHaveCount(2)
  await chooseSelectOption(page, 'Tag filter', 'maritime')
  await chooseSelectOption(page, 'Sort assets', 'Name Z to A')
  await expect(assets(page).first()).toContainText('00001')
  await search.fill('auroraa cobalt maritime')
  await expect(assets(page)).toHaveCount(2)
  await page.getByLabel('Saved view name').fill('Search fixture')
  await page.getByRole('button', { name: 'Save view' }).click()
  const views = page.getByRole('combobox', { name: 'Saved asset view' })
  await expect(views).toContainText('Search fixture')
  await chooseSelectOption(page, 'Saved asset view', 'Recent')
  await chooseSelectOption(page, 'Saved asset view', 'Search fixture')
  await expect(search).toHaveValue('auroraa cobalt maritime')
  await expect(assets(page)).toHaveCount(2)
  await search.fill('house 00000')
  await expect(assets(page)).toHaveCount(1)
  await expect(asset(page, 'aurora-lighthouse-00000.png')).toBeVisible()
  await search.fill('')
  await expect(assets(page)).toHaveCount(2)
  await page.getByTestId('open-command-palette').click()
  const palette = page.getByRole('dialog', { name: 'Command palette' })
  const input = palette.getByRole('combobox', { name: 'Search commands' })
  await input.fill('@aurora cobalt maritime')
  await expect(palette.getByRole('option')).toHaveCount(2)
  await expect(palette.locator('mark')).toHaveCount(0)
  await input.fill('@house 00000')
  await expect(palette.getByRole('option')).toHaveCount(1)
  await page.keyboard.press('Enter')
  await expect(palette).toHaveCount(0)
  await expect(asset(page, 'aurora-lighthouse-00000.png')).toHaveAttribute(
    'aria-selected',
    'true'
  )
  const inspector = page.locator('aside[aria-label="Inspector"]')
  if ((await inspector.getAttribute('data-visible')) !== 'true')
    await page.getByTestId('toggle-inspector-shelf').click()
  await inspector.getByLabel('Add tag').fill('freshmetadata')
  await inspector
    .getByRole('button', { name: 'Add to selected assets', exact: true })
    .click()
  await expect(inspector.getByLabel('Tag summary')).toContainText(
    'freshmetadata'
  )
  await page.getByTestId('open-command-palette').click()
  await input.fill('@aurora freshmetadata')
  await expect(palette.getByRole('option')).toHaveCount(1)
  await expect(palette.getByRole('option')).toContainText('00000')
})
