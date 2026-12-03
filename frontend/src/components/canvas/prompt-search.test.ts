import { expect, it } from 'bun:test'
import type { PromptInfo } from '../../../bindings/loom/internal/service'
import { filterPrompts } from './prompt-search'

const prompts: PromptInfo[] = [
  {
    id: 1,
    name: 'Landscape',
    text: 'mountain dusk',
    negative: 'blur',
    usageCount: 2,
  },
  { id: 2, name: '', text: 'portrait', negative: 'watermark', usageCount: 0 },
]

it('searches prompt name, main text and negative text without case sensitivity', () => {
  expect(filterPrompts(prompts, 'LAND')).toEqual([prompts[0]])
  expect(filterPrompts(prompts, 'MOUNTAIN')).toEqual([prompts[0]])
  expect(filterPrompts(prompts, 'WATERMARK')).toEqual([prompts[1]])
})
