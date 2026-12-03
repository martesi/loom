import { expect, test } from './test-fixtures'
import { openAssetsShelf, openFixtureRepo } from './test-helpers'

test('list thumbnails keep their size beside short and truncated filenames', async ({
  page,
}, testInfo) => {
  await openFixtureRepo(page, 'library-fixtures')
  await openAssetsShelf(page)
  const drawer = page.locator('aside[aria-label="Assets"]')
  const rows = drawer.locator('[role="listbox"] [role="option"]')
  await expect(rows).toHaveCount(4)
  await drawer.evaluate((element) => {
    element.style.width = '150px'
    element.style.minWidth = '150px'
  })
  await drawer.locator('[role="listbox"]').evaluate((element) => {
    element.style.width = '134px'
    element.style.minWidth = '0'
  })
  await rows.evaluateAll((items) => {
    for (const item of items) {
      Object.assign((item as HTMLElement).style, {
        width: '134px',
        minWidth: '0',
      })
    }
  })
  await rows
    .nth(0)
    .locator('span')
    .evaluate((element) => {
      element.textContent = 'short.png'
    })
  await rows
    .nth(1)
    .locator('span')
    .evaluate((element) => {
      element.textContent = 'a-very-long-filename-that-must-truncate.png'
    })

  const dimensions = await rows.evaluateAll((items) =>
    items.slice(0, 2).map((item) => {
      const image = item.querySelector('img')
      const filename = item.querySelector('span')
      if (!image || !filename) throw new Error('Asset row is incomplete')
      return {
        image: image.getBoundingClientRect().width,
        imageHeight: image.getBoundingClientRect().height,
        shrink: getComputedStyle(image).flexShrink,
        objectFit: getComputedStyle(image).objectFit,
        loading: image.loading,
        filename: filename.getBoundingClientRect().width,
        overflows: filename.scrollWidth > filename.clientWidth,
      }
    })
  )
  expect(dimensions.map(({ image }) => image)).toEqual([36, 36])
  expect(dimensions.map(({ imageHeight }) => imageHeight)).toEqual([36, 36])
  expect(dimensions.map(({ shrink }) => shrink)).toEqual(['0', '0'])
  expect(dimensions.map(({ objectFit }) => objectFit)).toEqual([
    'cover',
    'cover',
  ])
  expect(dimensions.map(({ loading }) => loading)).toEqual(['lazy', 'lazy'])
  expect(dimensions[0]?.overflows).toBe(false)
  expect(dimensions[1]?.overflows).toBe(true)
  await expect(drawer.locator('[role="listbox"]')).toHaveJSProperty(
    'scrollWidth',
    await drawer
      .locator('[role="listbox"]')
      .evaluate((element) => element.clientWidth)
  )
  await testInfo.attach('narrow-list-thumbnails', {
    body: await page.screenshot(),
    contentType: 'image/png',
  })
})
