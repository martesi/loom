import { afterEach, expect, it, mock, spyOn } from 'bun:test'
import { Toast } from '@base-ui-components/react/toast'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { createElement } from 'react'
import { SettingsService } from '../../bindings/loom/internal/service'
import { Toaster } from './ui/toast'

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

const { ViewLayoutSettings } = await import('./settings-view-layout')

afterEach(() => {
  cleanup()
  mock.restore()
})

it('loads and saves View layout width with the React canvas_layout_width key', async () => {
  const get = spyOn(SettingsService, 'Get').mockImplementation((_path, key) =>
    Promise.resolve(key === 'canvas_layout_width' ? '1800' : '120')
  )
  const set = spyOn(SettingsService, 'Set').mockResolvedValue(undefined)
  render(
    createElement(
      Toast.Provider,
      null,
      createElement(ViewLayoutSettings, { repoPath: '/repo' }),
      createElement(Toaster)
    )
  )

  await waitFor(() =>
    expect(get).toHaveBeenCalledWith('/repo', 'canvas_layout_width')
  )
  const trigger = screen.getByRole('combobox', { name: 'View layout width' })
  fireEvent.click(trigger)
  const option = await screen.findByRole('option', { name: '2400' })
  fireEvent.mouseMove(option)
  fireEvent.click(option)
  await waitFor(() =>
    expect(set).toHaveBeenCalledWith('/repo', 'canvas_layout_width', '2400')
  )
})
