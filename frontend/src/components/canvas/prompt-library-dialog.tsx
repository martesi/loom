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
import { filterPrompts } from './prompt-search'

interface Props {
  repoPath: string
  open: boolean
  onOpenChange: (open: boolean) => void
  attach?: {
    imageId: number
    isCurrent: () => boolean
    onAttached: () => Promise<void>
  }
}

export function PromptLibraryDialog({
  repoPath,
  open,
  onOpenChange,
  attach,
}: Props) {
  const [promptResult, setPromptResult] = useState<{
    repoPath: string
    items: PromptInfo[]
  }>({ repoPath: '', items: [] })
  const [selected, setSelected] = useState<PromptInfo | null>(null)
  const [search, setSearch] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [reloadKey, setReloadKey] = useState(0)
  const [name, setName] = useState('')
  const [text, setText] = useState('')
  const [negative, setNegative] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    setPromptResult({ repoPath, items: [] })
    setSelected(null)
    setSearch('')
    setError('')
  }, [repoPath])

  // biome-ignore lint/correctness/useExhaustiveDependencies: reloadKey is an explicit retry/refresh trigger.
  useEffect(() => {
    if (!open) return
    let current = true
    setLoading(true)
    setError('')
    void PromptService.ListPrompts(repoPath).then(
      (items) => {
        if (!current) return
        const nextPrompts = items ?? []
        setPromptResult({ repoPath, items: nextPrompts })
        setSelected(
          (previous) =>
            nextPrompts.find((item) => item.id === previous?.id) ?? null
        )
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
  }, [repoPath, open, reloadKey])

  const attachPrompt = (promptId: number) => {
    if (!attach?.isCurrent()) return
    setSaving(true)
    void PromptService.AttachPrompt(repoPath, attach.imageId, promptId)
      .then(attach.onAttached)
      .then(() => {
        setReloadKey((key) => key + 1)
        onOpenChange(false)
      })
      .catch((cause: unknown) => setError(String(cause)))
      .finally(() => setSaving(false))
  }

  const createAndAttach = () => {
    if (!attach || text.length === 0 || !attach.isCurrent()) return
    setSaving(true)
    void PromptService.CreateAndAttachPrompt(
      repoPath,
      attach.imageId,
      name.trim(),
      text,
      negative
    )
      .then(attach.onAttached)
      .then(() => {
        setName('')
        setText('')
        setNegative('')
        setReloadKey((key) => key + 1)
        onOpenChange(false)
      })
      .catch((cause: unknown) => setError(String(cause)))
      .finally(() => setSaving(false))
  }

  const visible = filterPrompts(
    promptResult.repoPath === repoPath ? promptResult.items : [],
    search
  )
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Backdrop className="fixed inset-0 z-[80] bg-black/30" />
        <Dialog.Popup className="fixed left-1/2 top-1/2 z-[80] grid max-h-[80vh] w-[min(700px,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 gap-3 overflow-auto rounded-lg border border-border bg-card p-5 text-ink shadow-xl outline-none">
          <Dialog.Title className="text-sm font-semibold">
            <Trans>Prompt library</Trans>
          </Dialog.Title>
          <Dialog.Description className="text-xs text-ink-muted">
            <Trans>Browse saved prompts for this repository.</Trans>
          </Dialog.Description>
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
                  setReloadKey((key) => key + 1)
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
                    aria-pressed={selected?.id === prompt.id}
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
                    {attach && (
                      <Button
                        variant="primary"
                        size="sm"
                        disabled={saving || !attach.isCurrent()}
                        onClick={() => attachPrompt(selected.id)}
                      >
                        <Trans>Use prompt</Trans>
                      </Button>
                    )}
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
          {attach && (
            <section className="grid gap-2 border-t border-border pt-3">
              <h3 className="text-xs font-semibold">
                <Trans>Create and attach prompt</Trans>
              </h3>
              <Input
                aria-label={t`Prompt name (optional)`}
                placeholder={t`Name (optional)`}
                value={name}
                onChange={(event) => setName(event.target.value)}
              />
              <textarea
                aria-label={t`Prompt text`}
                placeholder={t`Prompt text…`}
                value={text}
                onChange={(event) => setText(event.target.value)}
                rows={3}
                className="w-full rounded-md border border-input bg-card p-2 text-xs text-ink"
              />
              <textarea
                aria-label={t`Negative prompt (optional)`}
                placeholder={t`Negative prompt (optional)`}
                value={negative}
                onChange={(event) => setNegative(event.target.value)}
                rows={2}
                className="w-full rounded-md border border-input bg-card p-2 text-xs text-ink"
              />
              <Button
                variant="primary"
                size="sm"
                disabled={saving || text.length === 0 || !attach.isCurrent()}
                onClick={createAndAttach}
              >
                <Trans>Create and attach</Trans>
              </Button>
            </section>
          )}
          <Dialog.Close render={<Button variant="secondary" size="sm" />}>
            <Trans>Close</Trans>
          </Dialog.Close>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
