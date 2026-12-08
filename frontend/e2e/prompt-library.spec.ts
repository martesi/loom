import type { Locator } from '@playwright/test'
import { expect, test } from './test-fixtures'
import { asset, openFixtureRepo } from './test-helpers'

async function fillPromptName(dialog: Locator, name: string) {
  // The dialog first moves focus to Search; wait before filling another field.
  await expect(
    dialog.getByRole('textbox', { name: 'Search prompts' })
  ).toBeFocused()
  const field = dialog.getByRole('textbox', { name: 'Prompt name (optional)' })
  await field.fill(name)
  await expect(field).toHaveValue(name)
}

test('browse, reuse, create and isolate prompt records through Inspector', async ({
  page,
}) => {
  await openFixtureRepo(page, 'inspector-fixtures')
  const inspector = page.getByLabel('Inspector')
  const prompt = inspector.getByRole('textbox', { name: 'Prompt' })

  await asset(page, 'inspect-alpha.png').click()
  await prompt.fill('  shared exact prompt  ')
  await inspector.getByRole('button', { name: 'Save prompt' }).click()
  await expect(prompt).toHaveValue('  shared exact prompt  ')

  await page.getByTestId('repository-actions').click()
  await page.getByRole('menuitem', { name: 'Prompt library…' }).click()
  const library = page.getByRole('dialog', { name: 'Prompt library' })
  await expect(library).toBeVisible()
  await library
    .getByRole('textbox', { name: 'Search prompts' })
    .fill('SHARED EXACT')
  await expect(
    library.getByText('  shared exact prompt  ', { exact: true })
  ).toBeVisible()
  await expect(library.getByText('1 uses')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(library).toHaveCount(0)
  const repositoryActions = page.getByTestId('repository-actions')
  await expect(repositoryActions).toBeFocused()
  await repositoryActions.click()
  await page.getByRole('menuitem', { name: 'Prompt library…' }).click()
  await expect(library).toBeVisible()
  await page.mouse.click(8, 8)
  await expect(library).toHaveCount(0)
  await expect(repositoryActions).toBeFocused()

  await asset(page, 'inspect-beta.png').click()
  await inspector.getByRole('button', { name: 'Reuse prompt' }).click()
  const reuse = page.getByRole('dialog', { name: 'Prompt library' })
  await reuse
    .getByRole('textbox', { name: 'Search prompts' })
    .fill('shared exact')
  await reuse
    .getByRole('button')
    .filter({ hasText: 'shared exact' })
    .first()
    .click()
  await reuse.getByRole('button', { name: 'Use prompt' }).click()
  await expect(reuse).toHaveCount(0)
  await expect(prompt).toHaveValue('  shared exact prompt  ')

  await page.getByTestId('repository-actions').click()
  await page.getByRole('menuitem', { name: 'Prompt library…' }).click()
  const updatedLibrary = page.getByRole('dialog', { name: 'Prompt library' })
  await updatedLibrary
    .getByRole('textbox', { name: 'Search prompts' })
    .fill('shared exact')
  await expect(updatedLibrary.getByText('2 uses')).toBeVisible()
  await updatedLibrary.getByRole('button', { name: /Close/ }).click()

  await asset(page, 'inspect-alpha.png').click()
  await prompt.fill('edited unique prompt')
  await inspector.getByRole('button', { name: 'Save prompt' }).click()
  await page.getByTestId('repository-actions').click()
  await page.getByRole('menuitem', { name: 'Prompt library…' }).click()
  const editedLibrary = page.getByRole('dialog', { name: 'Prompt library' })
  const editedSearch = editedLibrary.getByRole('textbox', {
    name: 'Search prompts',
  })
  await editedSearch.fill('shared exact prompt')
  await expect(editedLibrary.getByText('1 uses')).toBeVisible()
  await editedSearch.fill('edited unique prompt')
  await expect(editedLibrary.getByText('1 uses')).toBeVisible()
  await editedLibrary.getByRole('button', { name: 'Close' }).click()
  await asset(page, 'inspect-beta.png').click()
  await expect(prompt).toHaveValue('  shared exact prompt  ')

  await inspector.getByRole('button', { name: 'Reuse prompt' }).click()
  const create = page.getByRole('dialog', { name: 'Prompt library' })
  await fillPromptName(create, 'Named prompt')
  await create
    .getByRole('textbox', { name: 'Prompt text' })
    .fill('  same main text  ')
  await create
    .getByRole('textbox', { name: 'Negative prompt (optional)' })
    .fill('  avoid blur  ')
  await create.getByRole('button', { name: 'Create and attach' }).click()
  await expect(create).toHaveCount(0)
  await expect(prompt).toHaveValue('  same main text  ')

  await prompt.fill('edited while retaining negative')
  await inspector.getByRole('button', { name: 'Save prompt' }).click()
  await expect(
    inspector.getByText('Negative:   avoid blur  ', { exact: true })
  ).toBeVisible()

  await asset(page, 'inspect-alpha.png').click()
  await inspector.getByRole('button', { name: 'Reuse prompt' }).click()
  const secondPrompt = page.getByRole('dialog', { name: 'Prompt library' })
  await fillPromptName(secondPrompt, 'Different negative')
  await secondPrompt
    .getByRole('textbox', { name: 'Prompt text' })
    .fill('  same main text  ')
  await secondPrompt
    .getByRole('textbox', { name: 'Negative prompt (optional)' })
    .fill('different negative')
  await secondPrompt.getByRole('button', { name: 'Create and attach' }).click()
  await expect(secondPrompt).toHaveCount(0)

  await asset(page, 'inspect-beta.png').click()
  await inspector.getByRole('button', { name: 'Reuse prompt' }).click()
  const duplicatePrompt = page.getByRole('dialog', { name: 'Prompt library' })
  await fillPromptName(duplicatePrompt, 'Duplicate name')
  await duplicatePrompt
    .getByRole('textbox', { name: 'Prompt text' })
    .fill('  same main text  ')
  await duplicatePrompt
    .getByRole('textbox', { name: 'Negative prompt (optional)' })
    .fill('different negative')
  await duplicatePrompt
    .getByRole('button', { name: 'Create and attach' })
    .click()
  await expect(duplicatePrompt).toHaveCount(0)

  await page.getByTestId('repository-actions').click()
  await page.getByRole('menuitem', { name: 'Prompt library…' }).click()
  const inspect = page.getByRole('dialog', { name: 'Prompt library' })
  const librarySearch = inspect.getByRole('textbox', { name: 'Search prompts' })
  await librarySearch.fill('Different negative')
  await expect(
    inspect.getByText('Different negative', { exact: true })
  ).toBeVisible()
  await expect(
    inspect.getByText('Duplicate name', { exact: true })
  ).toHaveCount(0)
  await inspect
    .getByRole('button')
    .filter({ hasText: 'Different negative' })
    .first()
    .click()
  await expect(
    inspect.getByText('  same main text  ', { exact: true })
  ).toBeVisible()
  await expect(
    inspect.getByText('different negative', { exact: true })
  ).toBeVisible()
  await librarySearch.fill('same main text')
  await expect(
    inspect.getByRole('button').filter({ hasText: /\d+ uses/ })
  ).toHaveCount(2)
  await librarySearch.fill('different negative')
  await inspect
    .getByRole('button')
    .filter({ hasText: 'Different negative' })
    .first()
    .click()
  await expect(
    inspect.getByText('different negative', { exact: true })
  ).toBeVisible()
  await inspect.getByRole('button', { name: 'Close' }).click()

  await asset(page, 'inspect-alpha.png').click()
  await asset(page, 'inspect-beta.png').click({ modifiers: ['Shift'] })
  await expect(inspector.getByText('2 assets selected')).toBeVisible()
  await expect(inspector.getByText('File', { exact: true })).toHaveCount(0)
  await prompt.fill('bulk prompt')
  await inspector.getByRole('button', { name: 'Save prompt' }).click()
  const confirmation = page.getByRole('dialog', {
    name: 'Replace prompts on # selected assets?',
  })
  await expect(confirmation).toBeVisible()
  await confirmation.getByRole('button', { name: 'Replace prompts' }).click()
  await expect(prompt).toHaveValue('bulk prompt')
})

test('prompt libraries stay isolated across repository switches', async ({
  page,
  context,
}) => {
  await openFixtureRepo(page, 'inspector-fixtures')
  const inspector = page.getByLabel('Inspector')
  await asset(page, 'inspect-alpha.png').click()
  await inspector
    .getByRole('textbox', { name: 'Prompt' })
    .fill('repo one prompt')
  await inspector.getByRole('button', { name: 'Save prompt' }).click()

  const repoTwo = await context.newPage()
  await openFixtureRepo(repoTwo, 'library-fixtures', { drawers: 'closed' })

  await page.getByRole('combobox', { name: 'Switch repository' }).click()
  const toRepoTwo = context.waitForEvent('page')
  await page.getByRole('option', { name: /library-fixtures/ }).click()
  const secondWindow = await toRepoTwo
  await secondWindow.waitForLoadState()
  await secondWindow.getByTestId('repository-actions').click()
  await secondWindow.getByRole('menuitem', { name: 'Prompt library…' }).click()
  const emptyLibrary = secondWindow.getByRole('dialog', {
    name: 'Prompt library',
  })
  await expect(emptyLibrary.getByText('No saved prompts yet.')).toBeVisible()
  await secondWindow.keyboard.press('Escape')

  await secondWindow
    .getByRole('combobox', { name: 'Switch repository' })
    .click()
  const backToRepoOne = context.waitForEvent('page')
  await secondWindow.getByRole('option', { name: /inspector-fixtures/ }).click()
  const firstRepoAgain = await backToRepoOne
  await firstRepoAgain.waitForLoadState()
  await firstRepoAgain.getByTestId('repository-actions').click()
  await firstRepoAgain
    .getByRole('menuitem', { name: 'Prompt library…' })
    .click()
  const firstLibrary = firstRepoAgain.getByRole('dialog', {
    name: 'Prompt library',
  })
  await firstLibrary
    .getByRole('textbox', { name: 'Search prompts' })
    .fill('repo one prompt')
  await expect(
    firstLibrary.getByText('repo one prompt', { exact: true })
  ).toBeVisible()
})

test('prompt library dialog remains readable in light and dark themes', async ({
  page,
}, testInfo) => {
  await openFixtureRepo(page, 'inspector-fixtures')
  await page.getByTestId('repository-actions').click()
  await page.getByRole('menuitem', { name: 'Prompt library…' }).click()
  await page
    .getByRole('dialog', { name: 'Prompt library' })
    .getByRole('button', { name: 'Close' })
    .click()
  await asset(page, 'inspect-alpha.png').click()
  const inspector = page.getByLabel('Inspector')
  await inspector
    .getByRole('textbox', { name: 'Prompt' })
    .fill('theme prompt text')
  await inspector.getByRole('button', { name: 'Save prompt' }).click()
  await inspector.getByRole('button', { name: 'Reuse prompt' }).click()
  const createPrompt = page.getByRole('dialog', { name: 'Prompt library' })
  await createPrompt
    .getByRole('textbox', { name: 'Prompt name (optional)' })
    .fill('Theme prompt')
  await createPrompt
    .getByRole('textbox', { name: 'Negative prompt (optional)' })
    .fill('theme negative')
  await createPrompt
    .getByRole('textbox', { name: 'Prompt text' })
    .fill('theme prompt text')
  await createPrompt.getByRole('button', { name: 'Create and attach' }).click()
  const repositoryActions = page.getByTestId('repository-actions')
  await repositoryActions.click()
  await page.getByRole('menuitem', { name: 'Settings…' }).click()
  const settings = page.getByRole('dialog', { name: 'Settings' })
  await settings.getByRole('combobox', { name: 'Theme' }).click()
  await page.getByRole('option', { name: 'Dark' }).click()
  await settings.getByRole('button', { name: 'Close' }).click()

  await repositoryActions.click()
  await page.getByRole('menuitem', { name: 'Prompt library…' }).click()
  const dialog = page.getByRole('dialog', { name: 'Prompt library' })
  await expect(
    dialog.getByRole('button').filter({ hasText: /uses/ }).first()
  ).toBeVisible()
  await dialog.getByRole('button').filter({ hasText: /uses/ }).first().click()
  await expect(
    dialog.getByRole('paragraph').filter({ hasText: 'theme prompt text' })
  ).toBeVisible()
  await testInfo.attach('prompt-library-dark-theme', {
    body: await page.screenshot(),
    contentType: 'image/png',
  })
  const darkColors = await dialog.evaluate((element) => {
    const style = getComputedStyle(element)
    return { background: style.backgroundColor, color: style.color }
  })
  expect(darkColors.background).not.toBe(darkColors.color)
  await page.keyboard.press('Escape')

  await repositoryActions.click()
  await page.getByRole('menuitem', { name: 'Settings…' }).click()
  const lightSettings = page.getByRole('dialog', { name: 'Settings' })
  await lightSettings.getByRole('combobox', { name: 'Theme' }).click()
  await page.getByRole('option', { name: 'Light' }).click()
  await lightSettings.getByRole('button', { name: 'Close' }).click()
  await repositoryActions.click()
  await page.getByRole('menuitem', { name: 'Prompt library…' }).click()
  const lightDialog = page.getByRole('dialog', { name: 'Prompt library' })
  await expect(
    lightDialog.getByRole('button').filter({ hasText: /uses/ }).first()
  ).toBeVisible()
  await lightDialog
    .getByRole('button')
    .filter({ hasText: /uses/ })
    .first()
    .click()
  await expect(
    lightDialog.getByRole('paragraph').filter({ hasText: 'theme prompt text' })
  ).toBeVisible()
  await testInfo.attach('prompt-library-light-theme', {
    body: await page.screenshot(),
    contentType: 'image/png',
  })
  const lightColors = await lightDialog.evaluate((element) => {
    const style = getComputedStyle(element)
    return { background: style.backgroundColor, color: style.color }
  })
  expect(lightColors.background).not.toBe(lightColors.color)
})
