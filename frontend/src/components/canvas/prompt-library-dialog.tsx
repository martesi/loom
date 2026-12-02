import { Dialog } from '@base-ui-components/react/dialog'
import { t } from '@lingui/core/macro'
import { Trans } from '@lingui/react/macro'
import { useEffect, useState } from 'react'
import {
  type PromptInfo,
  PromptService,
} from '../../../bindings/loom/internal/service'
import { Button } from '../ui/button'
import { Input } from '../ui/input'

export function PromptLibraryDialog({ repoPath }: { repoPath: string }) {
  const [open, setOpen] = useState(false)
  const [prompts, setPrompts] = useState<PromptInfo[]>([])
  const [selected, setSelected] = useState<PromptInfo | null>(null)
  const [search, setSearch] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  // biome-ignore lint/correctness/useExhaustiveDependencies: clear repository-scoped UI state when the active repository changes.
  useEffect(() => {
    setPrompts([])
    setSelected(null)
    setSearch('')
    setError('')
  }, [repoPath])

  useEffect(() => {
    if (!open) return
    let current = true
    setLoading(true)
    setError('')
    void PromptService.ListPrompts(repoPath).then(
      (items) => {
        if (!current) return
        setPrompts(items ?? [])
        setLoading(false)
      },
      (cause: unknown) => {
        if (!current) return
        setError(String(cause))
        setLoading(false)
      }
    )
    return () => {
      current = false
    }
  }, [repoPath, open])

  const visible = prompts.filter((prompt) =>
    [prompt.name, prompt.text, prompt.negative].some((value) =>
      value.toLocaleLowerCase().includes(search.toLocaleLowerCase())
    )
  )
  return (
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Button variant="ghost" size="sm" onClick={() => setOpen(true)}>
        <Trans>Prompt library…</Trans>
      </Button>
      <Dialog.Portal>
        <Dialog.Backdrop className="fixed inset-0 z-[80] bg-black/30" />
        <Dialog.Popup className="fixed left-1/2 top-1/2 z-[80] grid max-h-[80vh] w-[min(700px,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 gap-3 overflow-auto rounded-lg border border-border bg-card p-5 text-ink shadow-xl outline-none">
          <Dialog.Title className="text-sm font-semibold">
            <Trans>Prompt library</Trans>
          </Dialog.Title>
          <Input
            aria-label={t`Search prompts`}
            placeholder={t`Search prompts`}
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
          {error ? (
            <div role="alert" className="text-danger">
              {error}{' '}
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  setOpen(false)
                  requestAnimationFrame(() => setOpen(true))
                }}
              >
                <Trans>Retry</Trans>
              </Button>
            </div>
          ) : loading ? (
            <p className="text-ink-muted">
              <Trans>Loading prompts…</Trans>
            </p>
          ) : visible.length ? (
            <div className="grid min-h-48 grid-cols-2 gap-3">
              <div className="grid content-start gap-1 overflow-auto">
                {visible.map((prompt) => (
                  <button
                    type="button"
                    key={prompt.id}
                    onClick={() => setSelected(prompt)}
                    className="grid gap-1 rounded-md border border-border p-2 text-left hover:bg-accent"
                  >
                    <span className="truncate font-medium">
                      {prompt.name || prompt.text.slice(0, 80) || t`(Unnamed)`}
                    </span>
                    <span className="text-xs text-ink-muted">
                      {prompt.usageCount} <Trans>uses</Trans>
                    </span>
                  </button>
                ))}
              </div>
              <div className="grid content-start gap-2 rounded-md bg-surface p-3 text-xs">
                {selected ? (
                  <>
                    <strong>{selected.name || t`(Unnamed)`}</strong>
                    <p className="whitespace-pre-wrap break-words">
                      {selected.text}
                    </p>
                    <p className="whitespace-pre-wrap break-words text-ink-muted">
                      {selected.negative || t`(None)`}
                    </p>
                    <p>
                      {selected.usageCount} <Trans>uses</Trans>
                    </p>
                  </>
                ) : (
                  <p className="text-ink-muted">
                    <Trans>Select a prompt to inspect it.</Trans>
                  </p>
                )}
              </div>
            </div>
          ) : (
            <p className="text-ink-muted">
              {search
                ? t`No prompts match your search.`
                : t`No saved prompts yet.`}
            </p>
          )}
          <Dialog.Close render={<Button variant="secondary" size="sm" />}>
            <Trans>Close</Trans>
          </Dialog.Close>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
