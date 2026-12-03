import { afterEach, expect, it, mock, spyOn } from 'bun:test'
import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { createElement } from 'react'
import {
  ImageService,
  MediaService,
  SettingsService,
} from '../../bindings/loom/internal/service'

mock.module('@lingui/core/macro', () => ({
  plural: (count: number, messages: { one: string; other: string }) =>
    (count === 1 ? messages.one : messages.other).replace('#', String(count)),
  t: (parts: TemplateStringsArray, ...values: unknown[]) =>
    parts.reduce(
      (message, part, index) =>
        `${message}${part}${String(values[index] ?? '')}`,
      ''
    ),
}))
function Trans({ children }: { children: unknown }) {
  return children
}
function Plural({
  value,
  one,
  other,
}: {
  value: number
  one: string
  other: string
}) {
  return (value === 1 ? one : other).replace('#', String(value))
}
mock.module('@lingui/react/macro', () => ({ Trans, Plural }))

const { CompressionDialog } = await import('./compression-dialog')

function deferred<T = void>() {
  let resolve!: (value: T | PromiseLike<T>) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

afterEach(() => {
  cleanup()
  mock.restore()
})

for (const outcome of [
  'success',
  'transcode-failure',
  'reload-failure',
] as const) {
  it(`guards CompressionDialog (${outcome}) across unmount/repository switch`, async () => {
    spyOn(SettingsService, 'Get').mockResolvedValue('')
    spyOn(SettingsService, 'Set').mockResolvedValue(undefined)
    const transcodeDeferred = deferred<{ name: string; data: string }>()
    const transcodeSpy = spyOn(MediaService, 'Transcode').mockImplementation(
      () => transcodeDeferred.promise
    )
    const importSpy = spyOn(ImageService, 'ImportMedia').mockResolvedValue([
      200,
    ])
    const onChange = mock(async () => {
      if (outcome === 'reload-failure') throw new Error('reload failed')
    })
    const onClose = mock()
    const errorSpy = spyOn(console, 'error').mockImplementation(() => {})

    const view = render(
      createElement(CompressionDialog, {
        path: '/repo-a',
        assetIds: [11, 12],
        onClose,
        onChange,
      })
    )
    await act(async () => {
      await Promise.resolve()
    })
    await act(async () => {
      fireEvent.click(
        view.getByRole('button', { name: 'Compress', exact: true })
      )
      await Promise.resolve()
    })
    expect(transcodeSpy).toHaveBeenCalledWith('/repo-a', 11, expect.anything())

    view.unmount()

    await act(async () => {
      if (outcome === 'transcode-failure')
        transcodeDeferred.reject(new Error('transcode failed'))
      else transcodeDeferred.resolve({ name: '11.avif', data: 'abc' })
      await Promise.resolve()
      await Promise.resolve()
    })

    expect(transcodeSpy).toHaveBeenCalledTimes(1)
    expect(importSpy).not.toHaveBeenCalled()
    expect(onChange).not.toHaveBeenCalled()
    expect(onClose).not.toHaveBeenCalled()
    if (outcome === 'transcode-failure') expect(errorSpy).toHaveBeenCalled()
  })
}

it('reports partial CompressionDialog failures and refresh failure in current repository', async () => {
  spyOn(SettingsService, 'Get').mockResolvedValue('')
  spyOn(SettingsService, 'Set').mockResolvedValue(undefined)
  let count = 0
  spyOn(MediaService, 'Transcode').mockImplementation(async () => {
    count++
    if (count === 2) throw new Error('video not supported')
    return { name: 'ok.avif', data: 'abc' }
  })
  spyOn(ImageService, 'ImportMedia').mockResolvedValue([200])
  const onChange = mock(async () => {
    throw new Error('refresh failed')
  })
  const view = render(
    createElement(CompressionDialog, {
      path: '/repo-a',
      assetIds: [11, 12],
      onClose: mock(),
      onChange,
    })
  )
  await act(async () => {
    await Promise.resolve()
  })
  await act(async () => {
    fireEvent.click(view.getByRole('button', { name: 'Compress', exact: true }))
    await Promise.resolve()
  })
  expect(onChange).toHaveBeenCalledTimes(1)
  expect(view.getByRole('status').textContent).toBe('1 compressed, 1 failed')
  expect(view.getByText(/video not supported/)).toBeTruthy()
  expect(view.getByText(/refresh failed/)).toBeTruthy()
})

it('moves initial focus into the modal dialog and blocks dismissal while running', async () => {
  spyOn(SettingsService, 'Get').mockResolvedValue('')
  spyOn(SettingsService, 'Set').mockReturnValue(deferred<void>().promise)
  const onClose = mock()
  const view = render(
    createElement(
      'div',
      null,
      createElement('button', { type: 'button' }, 'Outside control'),
      createElement(CompressionDialog, {
        path: '/repo-a',
        assetIds: [11],
        onClose,
        onChange: async () => {},
      })
    )
  )
  await act(async () => {
    await Promise.resolve()
  })
  const dialog = view.getByRole('dialog', { name: 'Compress images' })
  expect(dialog.contains(document.activeElement)).toBe(true)

  await act(async () => {
    fireEvent.click(view.getByRole('button', { name: 'Compress', exact: true }))
    await Promise.resolve()
  })
  fireEvent.keyDown(dialog, { key: 'Escape' })
  expect(onClose).not.toHaveBeenCalled()
})

it('restores focus to returnFocusTo when closed by Close button or Escape (including tabIndex=-1 targets)', async () => {
  spyOn(SettingsService, 'Get').mockResolvedValue('')
  spyOn(SettingsService, 'Set').mockResolvedValue(undefined)
  for (const [tabIndex, dismiss] of [
    [0, 'close'],
    [-1, 'escape'],
  ] as const) {
    let open = false
    const renderTree = (trigger: HTMLButtonElement | null = null) =>
      createElement(
        'div',
        null,
        createElement('button', { type: 'button', tabIndex }, 'Row trigger'),
        open
          ? createElement(CompressionDialog, {
              path: '/repo-a',
              assetIds: [11],
              returnFocusTo: trigger,
              onClose: () => {
                open = false
              },
              onChange: async () => {},
            })
          : null
      )
    const view = render(renderTree(null))
    const trigger = view.getByRole('button', { name: 'Row trigger' })
    trigger.focus()
    open = true
    view.rerender(renderTree(trigger))
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    const dialog = view.getByRole('dialog', { name: 'Compress images' })
    expect(dialog.contains(document.activeElement)).toBe(true)

    if (dismiss === 'close')
      fireEvent.click(view.getByRole('button', { name: 'Close operation' }))
    else fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(open).toBe(false)
    view.rerender(renderTree(trigger))
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    expect(document.activeElement).toBe(trigger)
    cleanup()
  }
})
