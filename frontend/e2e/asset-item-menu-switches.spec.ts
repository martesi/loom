import { runtimeMethodID } from './bindings'
import { expect, test } from './test-fixtures'
import { asset, openAssetsShelf, openFixtureRepo } from './test-helpers'

const trashImagesMethodID = runtimeMethodID('imageservice.ts', 'TrashImages')
const purgeImagesMethodID = runtimeMethodID('imageservice.ts', 'PurgeImages')
const transcodeMethodID = runtimeMethodID('mediaservice.ts', 'Transcode')

for (const outcome of ['success', 'failure'] as const) {
  test(`ignores delayed TrashImages (${outcome}) after switching repositories`, async ({
    page,
  }) => {
    await openFixtureRepo(page, 'library-fixtures')
    await openAssetsShelf(page)

    let releaseRpc: () => void = () => {}
    let intercepted = false
    await page.route('**/wails/runtime', async (route) => {
      const body = route.request().postData() ?? ''
      if (!intercepted && body.includes(`"methodID":${trashImagesMethodID}`)) {
        intercepted = true
        await new Promise<void>((resolve) => {
          releaseRpc = resolve
        })
        if (outcome === 'failure') {
          await route.fulfill({
            status: 500,
            contentType: 'application/json',
            body: JSON.stringify({ error: 'stale trash rpc failure' }),
          })
          return
        }
      }
      await route.continue()
    })

    await asset(page, 'folder-gamma.png').click({ button: 'right' })
    await page
      .getByRole('menu')
      .getByRole('menuitem', { name: 'Trash selected Assets' })
      .click()
    const trashDialog = page.getByRole('dialog', {
      name: 'Move 1 asset to trash?',
    })
    await trashDialog.getByRole('button', { name: 'Move to trash' }).click()
    await expect.poll(() => intercepted).toBe(true)

    await openFixtureRepo(page, 'inspector-fixtures')
    await expect(asset(page, 'inspect-alpha.png')).toBeVisible()
    await asset(page, 'inspect-alpha.png').click()

    releaseRpc()
    await page.waitForTimeout(200)

    await expect(page.getByRole('alert')).toHaveCount(0)
    await expect(asset(page, 'inspect-alpha.png')).toHaveAttribute(
      'aria-selected',
      'true'
    )
    await expect(trashDialog).toHaveCount(0)
    await page.unrouteAll({ behavior: 'ignoreErrors' })
  })

  test(`ignores delayed PurgeImages (${outcome}) after switching repositories`, async ({
    page,
  }) => {
    await openFixtureRepo(page, 'library-fixtures')
    await openAssetsShelf(page)

    let releaseRpc: () => void = () => {}
    let intercepted = false
    await page.route('**/wails/runtime', async (route) => {
      const body = route.request().postData() ?? ''
      if (!intercepted && body.includes(`"methodID":${purgeImagesMethodID}`)) {
        intercepted = true
        await new Promise<void>((resolve) => {
          releaseRpc = resolve
        })
        if (outcome === 'failure') {
          await route.fulfill({
            status: 500,
            contentType: 'application/json',
            body: JSON.stringify({ error: 'stale purge rpc failure' }),
          })
          return
        }
      }
      await route.continue()
    })

    await asset(page, 'folder-gamma.png').click({ button: 'right' })
    await page
      .getByRole('menu')
      .getByRole('menuitem', { name: 'Permanently purge selected assets' })
      .click()
    const purgeDialog = page.getByRole('dialog', {
      name: 'Permanently delete 1 asset?',
    })
    await purgeDialog
      .getByRole('button', { name: 'Permanently delete' })
      .click()
    await expect.poll(() => intercepted).toBe(true)

    await openFixtureRepo(page, 'inspector-fixtures')
    await expect(asset(page, 'inspect-alpha.png')).toBeVisible()

    releaseRpc()
    await page.waitForTimeout(200)

    await expect(page.getByRole('alert')).toHaveCount(0)
    await expect(asset(page, 'inspect-alpha.png')).toBeVisible()
    await page.unrouteAll({ behavior: 'ignoreErrors' })
  })
}

test('ignores delayed CompressionDialog transcode failure after switching repositories', async ({
  page,
}) => {
  await openFixtureRepo(page, 'image-tools-fixtures')
  await openAssetsShelf(page)

  let releaseRpc: () => void = () => {}
  let intercepted = false
  await page.route('**/wails/runtime', async (route) => {
    const body = route.request().postData() ?? ''
    if (!intercepted && body.includes(`"methodID":${transcodeMethodID}`)) {
      intercepted = true
      await new Promise<void>((resolve) => {
        releaseRpc = resolve
      })
      await route.fulfill({
        status: 500,
        contentType: 'application/json',
        body: JSON.stringify({ error: 'stale transcode failure' }),
      })
      return
    }
    await route.continue()
  })

  await asset(page, 'image-tools-alpha.png').click({ button: 'right' })
  await page
    .getByRole('menu')
    .getByRole('menuitem', { name: 'Compress…' })
    .click()
  const dialog = page.getByRole('dialog', { name: 'Compress images' })
  await dialog.getByRole('button', { name: 'Compress', exact: true }).click()
  await expect.poll(() => intercepted).toBe(true)

  await openFixtureRepo(page, 'inspector-fixtures')
  await expect(asset(page, 'inspect-alpha.png')).toBeVisible()

  releaseRpc()
  await page.waitForTimeout(200)

  await expect(page.getByRole('alert')).toHaveCount(0)
  await expect(dialog).toHaveCount(0)
  await page.unrouteAll({ behavior: 'ignoreErrors' })
})
