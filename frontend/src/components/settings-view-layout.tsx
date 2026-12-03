import { t } from '@lingui/core/macro'
import { Trans } from '@lingui/react/macro'
import { useEffect, useState } from 'react'
import { SettingsService } from '../../bindings/loom/internal/service'
import {
  DEFAULT_GROUP_SPACING,
  GROUP_SPACING_CHOICES,
  GROUP_SPACING_KEY,
  parseGroupSpacing,
} from '../lib/group-spacing'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from './ui/select'
import { useToast } from './ui/toast'

const settingKey = 'canvas_layout_width'
const choices = ['', '1200', '1800', '2400']

export function ViewLayoutSettings({ repoPath }: { repoPath: string }) {
  const toast = useToast()
  const [width, setWidth] = useState('')
  const [pending, setPending] = useState(true)
  const [loadFailed, setLoadFailed] = useState(false)

  useEffect(() => {
    let active = true
    void SettingsService.Get(repoPath, settingKey).then(
      (value) => {
        if (!active) return
        setWidth(value)
        setPending(false)
      },
      () => {
        if (!active) return
        toast.add({ title: t`Could not load the View layout setting` })
        setLoadFailed(true)
      }
    )
    return () => {
      active = false
    }
  }, [repoPath, toast])

  function save(next: string | null) {
    if (next === null || !choices.includes(next)) return
    setPending(true)
    void SettingsService.Set(repoPath, settingKey, next)
      .then(
        () => setWidth(next),
        () => toast.add({ title: t`Could not save the View layout setting` })
      )
      .finally(() => setPending(false))
  }

  return (
    <div className="grid gap-4">
      <div className="grid gap-1">
        <label htmlFor="settings-view-layout-width" className="text-sm">
          <Trans>View layout width</Trans>
        </label>
        <Select
          value={width}
          onValueChange={save}
          disabled={pending || loadFailed}
        >
          <SelectTrigger
            id="settings-view-layout-width"
            aria-label={t`View layout width`}
          >
            <SelectValue>
              {width === '' ? <Trans>Use canvas width</Trans> : width}
            </SelectValue>
          </SelectTrigger>
          <SelectContent layerClassName="z-[90]">
            {width !== '' && !choices.includes(width) && (
              <SelectItem value={width}>{width}</SelectItem>
            )}
            <SelectItem value="">
              <Trans>Use canvas width</Trans>
            </SelectItem>
            <SelectItem value="1200">1200</SelectItem>
            <SelectItem value="1800">1800</SelectItem>
            <SelectItem value="2400">2400</SelectItem>
          </SelectContent>
        </Select>
        <p className="text-xs text-ink-muted">
          <Trans>
            Controls how View arranges components. The canvas width is sampled
            when arranging; resizing does not rearrange the board.
          </Trans>
        </p>
      </div>
      <GroupSpacingSettings repoPath={repoPath} />
    </div>
  )
}

function GroupSpacingSettings({ repoPath }: { repoPath: string }) {
  const toast = useToast()
  const [spacing, setSpacing] = useState(DEFAULT_GROUP_SPACING)
  const [pending, setPending] = useState(true)
  const [loadFailed, setLoadFailed] = useState(false)

  useEffect(() => {
    let active = true
    void SettingsService.Get(repoPath, GROUP_SPACING_KEY).then(
      (value) => {
        if (!active) return
        setSpacing(parseGroupSpacing(value))
        setPending(false)
      },
      () => {
        if (!active) return
        setLoadFailed(true)
        toast.add({ title: t`Could not load the Group spacing setting` })
      }
    )
    return () => {
      active = false
    }
  }, [repoPath, toast])

  function save(value: string | null) {
    if (
      value === null ||
      !GROUP_SPACING_CHOICES.some((choice) => String(choice) === value)
    )
      return
    setPending(true)
    void SettingsService.Set(
      repoPath,
      GROUP_SPACING_KEY,
      value === String(DEFAULT_GROUP_SPACING) ? '' : value
    )
      .then(
        () => setSpacing(parseGroupSpacing(value)),
        () => toast.add({ title: t`Could not save the Group spacing setting` })
      )
      .finally(() => setPending(false))
  }

  return (
    <div className="grid gap-1">
      <label htmlFor="settings-group-spacing" className="text-sm">
        <Trans>Group spacing</Trans>
      </label>
      <Select
        value={String(spacing)}
        onValueChange={save}
        disabled={pending || loadFailed}
      >
        <SelectTrigger
          id="settings-group-spacing"
          aria-label={t`Group spacing`}
        >
          <SelectValue>
            {spacing === DEFAULT_GROUP_SPACING ? (
              <Trans>120 (default)</Trans>
            ) : (
              spacing
            )}
          </SelectValue>
        </SelectTrigger>
        <SelectContent layerClassName="z-[90]">
          {GROUP_SPACING_CHOICES.map((choice) => (
            <SelectItem key={choice} value={String(choice)}>
              {choice === DEFAULT_GROUP_SPACING ? (
                <Trans>120 (default)</Trans>
              ) : (
                choice
              )}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <p className="text-xs text-ink-muted">
        <Trans>
          Space between groups in canvas units. Applies the next time you
          auto-arrange View or arrange the whole canvas in Edit.
        </Trans>
      </p>
    </div>
  )
}
