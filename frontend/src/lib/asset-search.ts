import MiniSearch from 'minisearch'
import {
  type LibraryRow,
  LibraryService,
} from '../../bindings/loom/internal/service'

type Metadata = Pick<
  LibraryRow,
  'id' | 'fileName' | 'filePath' | 'promptText' | 'tags'
>

export function createAssetSearch(rows: Metadata[]) {
  const index = new MiniSearch<Metadata>({
    fields: ['fileName', 'filePath', 'promptText', 'tags'],
    extractField: (row, field) =>
      field === 'tags'
        ? (row.tags ?? []).join(' ')
        : row[field as keyof Metadata],
    tokenize: tokenize,
  })
  index.addAll(rows)
  const paths = rows.map((row) => ({
    id: row.id,
    path: row.filePath.toLowerCase(),
  }))
  return {
    search(query: string): number[] {
      const terms = tokenize(query.toLowerCase())
      if (!terms.length) return []
      let scores: Map<number, number> | undefined
      for (const term of terms) {
        const numeric = /\d/.test(term)
        const matches = new Map(
          index
            .search(term, {
              prefix: !numeric,
              fuzzy: !numeric && term.length >= 5 ? 0.2 : false,
            })
            .map((result) => [result.id as number, result.score])
        )
        // MiniSearch indexes words, so preserve literal mid-filename fragments.
        for (const { id, path } of paths) {
          if (matchesPathFragment(path, term))
            matches.set(id, (matches.get(id) ?? 0) + 1)
        }
        if (!scores) scores = matches
        else {
          for (const [id, score] of scores) {
            const next = matches.get(id)
            if (next === undefined) scores.delete(id)
            else scores.set(id, score + next)
          }
        }
        if (!scores.size) break
      }
      return [...(scores ?? [])].sort((a, b) => b[1] - a[1]).map(([id]) => id)
    },
  }
}

function tokenize(value: string): string[] {
  return value.match(/[\p{L}\p{N}]+/gu) ?? []
}

function matchesPathFragment(path: string, term: string) {
  let offset = path.indexOf(term)
  while (offset >= 0) {
    const before = path[offset - 1] ?? ''
    const after = path[offset + term.length] ?? ''
    if (
      (!/^\d/.test(term) || !/\d/.test(before)) &&
      (!/\d$/.test(term) || !/\d/.test(after))
    )
      return true
    offset = path.indexOf(term, offset + 1)
  }
  return false
}

type AssetIndex = ReturnType<typeof createAssetSearch>
type SearchRow = Metadata & Pick<LibraryRow, 'trashed'>
type Entry = {
  path: string
  refresh: number
  index?: AssetIndex
  promise: Promise<{ index: AssetIndex; rows: SearchRow[] }>
}
export function createAssetSearchCache(
  load: (path: string) => Promise<LibraryRow[] | null>
) {
  let current: Entry | undefined
  return {
    load(path: string, refresh: number) {
      if (current?.path === path && current.refresh === refresh)
        return current.promise
      const entry: Entry = {
        path,
        refresh,
        promise: load(path).then((rows) => {
          const metadata = (rows ?? []).map(
            ({ id, fileName, filePath, promptText, tags, trashed }) => ({
              id,
              fileName,
              filePath,
              promptText,
              tags,
              trashed,
            })
          )
          const index = createAssetSearch(metadata)
          entry.index = index
          return { rows: metadata, index }
        }),
      }
      current = entry
      void entry.promise.catch(() => {
        if (current === entry) current = undefined
      })
      return entry.promise
    },
    ready(path: string, refresh: number) {
      return current?.path === path && current.refresh === refresh
        ? current.index
        : undefined
    },
    clear(path: string) {
      if (current?.path === path) current = undefined
    },
  }
}

const cache = createAssetSearchCache((path) =>
  LibraryService.ListImages(path, {
    search: '',
    placement: '',
    status: 'all',
    tagId: 0,
  })
)
export const loadAssetSearch = cache.load
export const readyAssetSearch = cache.ready
export const clearAssetSearch = cache.clear
