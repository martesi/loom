import { afterEach, expect, it, mock, spyOn } from 'bun:test'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { createElement } from 'react'
import { PromptService } from '../../../bindings/loom/internal/service'

mock.module('@lingui/core/macro', () => ({
  t: (parts: TemplateStringsArray, ...values: unknown[]) =>
    parts.reduce(
      (text, part, index) => `${text}${part}${String(values[index] ?? '')}`,
      ''
    ),
}))
function Trans({ children }: { children: unknown }) {
  return children
}
mock.module('@lingui/react/macro', () => ({ Trans }))
const { PromptLibraryDialog } = await import('./prompt-library-dialog')

afterEach(() => {
  cleanup()
  mock.restore()
})

it('ignores a late prompt list response from a previous repository', async () => {
  let resolveOld: (items: never[]) => void = () => {}
  let resolveNew: (items: never[]) => void = () => {}
  const list = spyOn(PromptService, 'ListPrompts').mockImplementation(
    (repoPath) =>
      new Promise((resolve) => {
        if (repoPath === '/first')
          resolveOld = resolve as (items: never[]) => void
        else resolveNew = resolve as (items: never[]) => void
      })
  )
  const renderDialog = (repoPath: string) =>
    createElement(PromptLibraryDialog, {
      repoPath,
      open: true,
      onOpenChange: () => {},
    })
  const view = render(renderDialog('/first'))
  await waitFor(() => expect(list).toHaveBeenCalledTimes(1))
  view.rerender(renderDialog('/second'))
  await waitFor(() => expect(list).toHaveBeenCalledTimes(2))

  await act(async () =>
    resolveOld([
      {
        id: 1,
        name: 'old repository prompt',
        text: 'old text',
        negative: '',
        usageCount: 1,
      },
    ] as never[])
  )
  expect(screen.queryByText('old repository prompt')).toBeNull()
  await act(async () =>
    resolveNew([
      {
        id: 2,
        name: 'new repository prompt',
        text: 'new text',
        negative: '',
        usageCount: 1,
      },
    ] as never[])
  )
  expect(await screen.findByText('new repository prompt')).toBeTruthy()
})

it('ignores a late attach after the dialog closes and opens a new session', async () => {
  let resolveAttach: () => void = () => {}
  const attachPrompt = spyOn(PromptService, 'AttachPrompt').mockImplementation(
    () =>
      new Promise((resolve) => {
        resolveAttach = resolve
      })
  )
  const listPrompts = spyOn(PromptService, 'ListPrompts').mockResolvedValue([
    { id: 1, name: 'saved', text: 'saved text', negative: '', usageCount: 1 },
  ] as never[])
  const onOpenChange = mock(() => {})
  const onAttached = mock(async () => {})
  const attach = {
    imageId: 9,
    scope: 'scope',
    isCurrent: () => true,
    captureCurrent: () => () => true,
    onAttached,
  }
  const renderDialog = (open: boolean) =>
    createElement(PromptLibraryDialog, {
      repoPath: '/repo',
      open,
      onOpenChange,
      attach,
    })
  const view = render(renderDialog(true))
  await screen.findByText('saved')
  await screen.getByRole('button', { name: 'saved 1 uses' }).click()
  await screen.getByRole('button', { name: 'Use prompt' }).click()
  expect(attachPrompt).toHaveBeenCalledTimes(1)
  view.rerender(renderDialog(false))
  view.rerender(renderDialog(true))
  await screen.findByText('saved')
  await act(async () => resolveAttach())
  expect(onAttached).not.toHaveBeenCalled()
  expect(onOpenChange).not.toHaveBeenCalledWith(false)
  expect(screen.getByRole('dialog')).toBeTruthy()
  expect(listPrompts).toHaveBeenCalled()
})

it('clears canceled search and create drafts, and does not show filtered selection', async () => {
  spyOn(PromptService, 'ListPrompts').mockResolvedValue([
    { id: 1, name: 'alpha', text: 'alpha text', negative: '', usageCount: 1 },
    { id: 2, name: 'beta', text: 'beta text', negative: '', usageCount: 1 },
  ] as never[])
  const props = (open: boolean) =>
    createElement(PromptLibraryDialog, {
      repoPath: '/repo',
      open,
      onOpenChange: () => {},
      attach: {
        imageId: 1,
        scope: 'one',
        isCurrent: () => true,
        captureCurrent: () => () => true,
        onAttached: async () => {},
      },
    })
  const view = render(props(true))
  await screen.findByText('alpha')
  await screen.getByRole('button', { name: 'alpha 1 uses' }).click()
  expect(
    screen.getByRole('button', { name: 'alpha 1 uses' }).getAttribute('class')
  ).toContain('bg-primary-soft')
  const search = screen.getByRole('textbox', {
    name: 'Search prompts',
  }) as HTMLInputElement
  fireEvent.change(search, { target: { value: 'beta' } })
  fireEvent.change(
    screen.getByRole('textbox', { name: 'Prompt name (optional)' }),
    { target: { value: 'canceled name' } }
  )
  fireEvent.change(screen.getByRole('textbox', { name: 'Prompt text' }), {
    target: { value: 'canceled text' },
  })
  fireEvent.change(
    screen.getByRole('textbox', { name: 'Negative prompt (optional)' }),
    { target: { value: 'canceled negative' } }
  )
  expect(screen.queryByText('alpha text')).toBeNull()
  expect(screen.getByText('Select a prompt to inspect it.')).toBeTruthy()
  view.rerender(props(false))
  view.rerender(props(true))
  await screen.findByText('alpha')
  expect(
    (
      screen.getByRole('textbox', {
        name: 'Search prompts',
      }) as HTMLInputElement
    ).value
  ).toBe('')
  expect(
    (
      screen.getByRole('textbox', {
        name: 'Prompt name (optional)',
      }) as HTMLInputElement
    ).value
  ).toBe('')
  expect(
    (
      screen.getByRole('textbox', {
        name: 'Prompt text',
      }) as HTMLTextAreaElement
    ).value
  ).toBe('')
  expect(
    (
      screen.getByRole('textbox', {
        name: 'Negative prompt (optional)',
      }) as HTMLTextAreaElement
    ).value
  ).toBe('')
})

it('ignores a late create-and-attach completion after the image changes', async () => {
  let resolveCreate: () => void = () => {}
  const createPrompt = spyOn(
    PromptService,
    'CreateAndAttachPrompt'
  ).mockImplementation(
    () =>
      new Promise((resolve) => {
        resolveCreate = resolve
      })
  )
  spyOn(PromptService, 'ListPrompts').mockResolvedValue([])
  const onOpenChange = mock(() => {})
  const onAttached = mock(async () => {})
  let currentImage = 3
  const props = (imageId: number, open: boolean) =>
    createElement(PromptLibraryDialog, {
      repoPath: '/repo',
      open,
      onOpenChange,
      attach: {
        imageId,
        scope: `image-${imageId}`,
        isCurrent: () => currentImage === imageId,
        captureCurrent: () => () => currentImage === imageId,
        onAttached,
      },
    })
  const view = render(props(3, true))
  const text = await screen.findByRole('textbox', { name: 'Prompt text' })
  fireEvent.change(text, { target: { value: 'new prompt' } })
  await screen.getByRole('button', { name: 'Create and attach' }).click()
  expect(createPrompt).toHaveBeenCalledTimes(1)
  currentImage = 4
  view.rerender(props(4, true))
  await act(async () => resolveCreate())
  expect(onAttached).not.toHaveBeenCalled()
  expect(onOpenChange).not.toHaveBeenCalledWith(false)
  expect(
    (
      screen.getByRole('textbox', {
        name: 'Prompt text',
      }) as HTMLTextAreaElement
    ).value
  ).toBe('')
})

it('ignores a pending attach after unmounting and remounting the same scope', async () => {
  let resolveAttach: () => void = () => {}
  const attachPrompt = spyOn(PromptService, 'AttachPrompt').mockImplementation(
    () =>
      new Promise((resolve) => {
        resolveAttach = resolve
      })
  )
  spyOn(PromptService, 'ListPrompts').mockResolvedValue([
    { id: 1, name: 'saved', text: 'saved text', negative: '', usageCount: 1 },
  ] as never[])
  const onOpenChange = mock(() => {})
  const onAttached = mock(async () => {})
  const renderDialog = () =>
    createElement(PromptLibraryDialog, {
      repoPath: '/repo',
      open: true,
      onOpenChange,
      attach: {
        imageId: 9,
        scope: 'scope',
        isCurrent: () => true,
        captureCurrent: () => () => true,
        onAttached,
      },
    })
  const view = render(renderDialog())
  await screen.findByText('saved')
  await screen.getByRole('button', { name: 'saved 1 uses' }).click()
  await screen.getByRole('button', { name: 'Use prompt' }).click()
  expect(attachPrompt).toHaveBeenCalledTimes(1)
  view.unmount()

  render(renderDialog())
  fireEvent.change(
    await screen.findByRole('textbox', { name: 'Prompt text' }),
    {
      target: { value: 'new draft' },
    }
  )
  await act(async () => resolveAttach())

  expect(onAttached).not.toHaveBeenCalled()
  expect(onOpenChange).not.toHaveBeenCalledWith(false)
  expect(
    (
      screen.getByRole('textbox', {
        name: 'Prompt text',
      }) as HTMLTextAreaElement
    ).value
  ).toBe('new draft')
  expect(screen.getByRole('dialog')).toBeTruthy()
})

it('ignores a pending create-and-attach after unmounting and remounting the same scope', async () => {
  let resolveCreate: () => void = () => {}
  const createPrompt = spyOn(
    PromptService,
    'CreateAndAttachPrompt'
  ).mockImplementation(
    () =>
      new Promise((resolve) => {
        resolveCreate = resolve
      })
  )
  spyOn(PromptService, 'ListPrompts').mockResolvedValue([])
  const onOpenChange = mock(() => {})
  const onAttached = mock(async () => {})
  const renderDialog = () =>
    createElement(PromptLibraryDialog, {
      repoPath: '/repo',
      open: true,
      onOpenChange,
      attach: {
        imageId: 9,
        scope: 'scope',
        isCurrent: () => true,
        captureCurrent: () => () => true,
        onAttached,
      },
    })
  const view = render(renderDialog())
  fireEvent.change(
    await screen.findByRole('textbox', { name: 'Prompt text' }),
    {
      target: { value: 'old prompt' },
    }
  )
  await screen.getByRole('button', { name: 'Create and attach' }).click()
  expect(createPrompt).toHaveBeenCalledTimes(1)
  view.unmount()

  render(renderDialog())
  fireEvent.change(
    await screen.findByRole('textbox', { name: 'Prompt text' }),
    {
      target: { value: 'new draft' },
    }
  )
  await act(async () => resolveCreate())

  expect(onAttached).not.toHaveBeenCalled()
  expect(onOpenChange).not.toHaveBeenCalledWith(false)
  expect(
    (
      screen.getByRole('textbox', {
        name: 'Prompt text',
      }) as HTMLTextAreaElement
    ).value
  ).toBe('new draft')
  expect(screen.getByRole('dialog')).toBeTruthy()
})
