import { expect, test } from 'bun:test'
import { parseGroupSpacing } from './group-spacing'

test('rejects invalid stored values and restores the default', () => {
  for (const value of ['', '0', '-60', 'NaN', 'Infinity', ' 60', '61']) {
    expect(parseGroupSpacing(value)).toBe(120)
  }
  expect(parseGroupSpacing('60')).toBe(60)
  expect(parseGroupSpacing('120')).toBe(120)
})
