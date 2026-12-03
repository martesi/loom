import { expect, test } from './test-fixtures'
import { openFixtureRepo } from './test-helpers'

test('select labels stay aligned when selection changes', async ({
  page,
}, testInfo) => {
  await openFixtureRepo(page, 'direct-fixtures', { drawers: 'closed' })
  await page.keyboard.press('ControlOrMeta+,')
  const theme = page
    .getByRole('dialog', { name: 'Settings' })
    .getByLabel('Theme')
  const system = page.getByRole('option', { name: 'System', exact: true })
  const light = page.getByRole('option', { name: 'Light', exact: true })

  await theme.click()
  await expect(system).toHaveAttribute('aria-selected', 'true')
  await expect(light).toHaveAttribute('aria-selected', 'false')
  await expect(system.locator('svg.lucide-check')).toBeVisible()
  await expect(light.locator('svg.lucide-check')).toHaveCount(0)
  const beforeSystem = await system
    .locator(':scope > :last-child')
    .boundingBox()
  const beforeLight = await light.locator(':scope > :last-child').boundingBox()
  expect(beforeSystem).not.toBeNull()
  expect(beforeLight).not.toBeNull()
  expect(beforeSystem?.x).toBe(beforeLight?.x)
  await page.screenshot({ path: testInfo.outputPath('select-before.png') })

  await light.click()
  await expect(theme).toHaveText('light')
  await theme.click()
  await expect(system).toHaveAttribute('aria-selected', 'false')
  await expect(light).toHaveAttribute('aria-selected', 'true')
  await expect(system.locator('svg.lucide-check')).toHaveCount(0)
  await expect(light.locator('svg.lucide-check')).toBeVisible()
  const afterSystem = await system.locator(':scope > :last-child').boundingBox()
  const afterLight = await light.locator(':scope > :last-child').boundingBox()
  expect(afterSystem?.x).toBe(beforeSystem?.x)
  expect(afterLight?.x).toBe(beforeLight?.x)
  await page.screenshot({ path: testInfo.outputPath('select-after.png') })
})
