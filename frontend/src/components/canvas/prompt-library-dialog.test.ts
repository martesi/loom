import { afterEach, expect, it, mock, spyOn } from 'bun:test'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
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
