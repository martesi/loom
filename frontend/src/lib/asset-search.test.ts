import { describe, expect, it } from 'bun:test'
import { createAssetSearch, createAssetSearchCache } from './asset-search'

const rows = [
  {
    id: 1,
    fileName: 'aurora_lighthouse_00000.png',
    filePath: '/fixture/aurora_lighthouse_00000.png',
    promptText: 'cobalt coastal light',
    tags: ['maritime'],
  },
  {
    id: 2,
    fileName: 'aurora_lighthouse_00001.png',
    filePath: '/fixture/aurora_lighthouse_00001.png',
    promptText: 'cobalt coastal light',
    tags: ['maritime'],
  },
  {
    id: 3,
    fileName: 'quiet.png',
    filePath: '/fixture/quiet.png',
    promptText: 'cobalt coastal light and landscape',
    tags: ['favorite'],
  },
]

describe('asset search', () => {
  const index = createAssetSearch(rows)
  it('requires every term across fields', () => {
    expect(index.search('aurora cobalt maritime').sort()).toEqual([1, 2])
    expect(index.search('aurora cobalt favorite')).toEqual([])
  })
  it('supports prefix, typo and filename fragments without fuzzy numbers', () => {
    expect(index.search('auror').sort()).toEqual([1, 2])
    expect(index.search('auroraa').sort()).toEqual([1, 2])
    expect(index.search('lighthouse_00000')).toEqual([1])
    expect(index.search('house_00001')).toEqual([2])
    expect(index.search('land')).toEqual([3])
  })
  it('does not return all records for empty or punctuation-only input', () => {
    expect(index.search('')).toEqual([])
    expect(index.search('---')).toEqual([])
  })
  it('does not fuzzy match alphanumeric serial numbers', () => {
    const numbered = createAssetSearch([
      {
        ...rows[0],
        id: 4,
        fileName: 'img12345.png',
        filePath: '/img12345.png',
      },
      {
        ...rows[1],
        id: 5,
        fileName: 'img12346.png',
        filePath: '/img12346.png',
      },
    ])
    expect(numbered.search('img12345')).toEqual([4])
    expect(numbered.search('12345')).toEqual([4])
  })
})

it('shares a build, invalidates on refresh, and isolates repositories', async () => {
  let loads = 0
  const cache = createAssetSearchCache(async (path) => {
    loads++
    return [
      {
        ...rows[path === 'a' ? 0 : 2],
        thumbUrl: '',
        width: 0,
        height: 0,
        placed: false,
        paired: false,
        createdAt: '',
        archived: false,
        trashed: false,
        missing: false,
        groupId: 0,
      },
    ]
  })
  const first = cache.load('a', 0)
  expect(cache.load('a', 0)).toBe(first)
  await first
  expect(cache.ready('a', 0)?.search('aurora')).toEqual([1])
  await cache.load('a', 1)
  expect(cache.ready('a', 0)).toBeUndefined()
  await cache.load('b', 0)
  expect(cache.ready('a', 1)).toBeUndefined()
  expect(cache.ready('b', 0)?.search('aurora')).toEqual([])
  cache.clear('a')
  expect(cache.ready('b', 0)).toBeDefined()
  expect(loads).toBe(3)
})
