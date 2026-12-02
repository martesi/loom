import { t } from '@lingui/core/macro'
import { Trans } from '@lingui/react/macro'
import { useEffect, useState } from 'react'
import type { AssetLayout, AssetSort, AssetView } from '../../lib/asset-views'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../ui/select'
import { Tooltip } from '../ui/tooltip'

interface Props {
  views: AssetView[]
  savedViewIds: Set<string>
  selectedViewId: string
  viewsLoaded: boolean
  loadError: boolean
  saveStatus: 'saving' | 'saved' | null
  sort: AssetSort
  layout: AssetLayout
  density: number
  fit: 'cover' | 'contain'
  overlays: {
    filename: boolean
    dimensions: boolean
    tags: boolean
    prompt: boolean
  }
  onSelectView: (id: string) => void
  onRetryLoad: () => void
  onSaveView: (id: string, name: string) => void
  onDeleteView: (id: string) => void
  onSortChange: (sort: AssetSort) => void
  onLayoutChange: (layout: AssetLayout) => void
  onDensityChange: (density: number) => void
  onFitChange: (fit: 'cover' | 'contain') => void
  onOverlayChange: (key: keyof Props['overlays'], checked: boolean) => void
}

const buttonClass =
  'h-7 rounded-sm border border-black/12 px-2 text-[11px] font-medium text-ink-muted outline-none hover:bg-black/[0.03] focus-visible:ring-2 focus-visible:ring-primary/40 disabled:opacity-40'
const inputClass =
  'h-7 min-w-0 rounded-sm border border-black/12 bg-card px-2 text-[11px] text-ink outline-none focus-visible:ring-2 focus-visible:ring-primary/40'

export function AssetViewControls(props: Props) {
  const [viewName, setViewName] = useState('')
  const selectedView = props.views.find(
    (view) => view.id === props.selectedViewId
  )
  const isSavedView = props.savedViewIds.has(props.selectedViewId)

  useEffect(() => {
    setViewName(isSavedView ? (selectedView?.name ?? '') : '')
  }, [isSavedView, selectedView?.name])

  return (
    <div className="grid gap-2 border-b border-border p-2">
      {props.loadError ? (
        <div
          role="alert"
          className="flex items-center justify-between gap-2 text-[10px] text-danger"
        >
          <Trans>Saved views could not be loaded.</Trans>
          <button
            type="button"
            className={buttonClass}
            onClick={props.onRetryLoad}
          >
            <Trans>Retry</Trans>
          </button>
        </div>
      ) : !props.viewsLoaded ? (
        <span role="status" className="text-[10px] text-ink-muted">
          <Trans>Loading saved views…</Trans>
        </span>
      ) : null}
      <div className="flex gap-1.5">
        <Select
          items={props.views.map((view) => ({
            value: view.id,
            label:
              view.id === 'default-recent'
                ? t`Recent`
                : view.id === 'default-unpaired'
                  ? t`Unpaired`
                  : view.name,
          }))}
          value={props.selectedViewId}
          onValueChange={(value) => {
            if (typeof value === 'string') props.onSelectView(value)
          }}
        >
          <SelectTrigger
            aria-label={t`Saved asset view`}
            className={`${inputClass} min-w-0 flex-1 rounded-sm px-2 py-0`}
            disabled={!props.viewsLoaded || props.saveStatus === 'saving'}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {props.views.map((view) => (
              <SelectItem key={view.id} value={view.id}>
                {view.id === 'default-recent'
                  ? t`Recent`
                  : view.id === 'default-unpaired'
                    ? t`Unpaired`
                    : view.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {isSavedView && (
          <button
            type="button"
            aria-label={t`Delete saved view`}
            className={buttonClass}
            disabled={!props.viewsLoaded || props.saveStatus === 'saving'}
            onClick={() => props.onDeleteView(props.selectedViewId)}
          >
            <Trans>Delete</Trans>
          </button>
        )}
      </div>
      <div className="grid grid-cols-[1fr_auto] gap-1.5">
        <input
          aria-label={t`Saved view name`}
          className={inputClass}
          placeholder={t`Name this view`}
          value={viewName}
          onChange={(event) => setViewName(event.target.value)}
        />
        <button
          type="button"
          className={buttonClass}
          disabled={
            !viewName.trim() ||
            !props.viewsLoaded ||
            props.saveStatus === 'saving'
          }
          onClick={() =>
            props.onSaveView(props.selectedViewId, viewName.trim())
          }
        >
          {isSavedView ? <Trans>Save changes</Trans> : <Trans>Save view</Trans>}
        </button>
      </div>
      {props.saveStatus && (
        <span role="status" className="text-[10px] text-ink-muted">
          {props.saveStatus === 'saving' ? (
            <Trans>Saving view…</Trans>
          ) : (
            <Trans>View saved</Trans>
          )}
        </span>
      )}
      <div className="flex flex-wrap items-center gap-1">
        <Tooltip label={t`Gallery view`} shortcut="Mod+Shift+1">
          <button
            type="button"
            aria-label={t`Gallery view`}
            aria-pressed={props.layout === 'gallery'}
            className={`${buttonClass} aria-pressed:bg-primary-soft aria-pressed:text-ink`}
            onClick={() => props.onLayoutChange('gallery')}
          >
            ▦
          </button>
        </Tooltip>
        <Tooltip label={t`List view`} shortcut="Mod+Shift+2">
          <button
            type="button"
            aria-label={t`List view`}
            aria-pressed={props.layout === 'list'}
            className={`${buttonClass} aria-pressed:bg-primary-soft aria-pressed:text-ink`}
            onClick={() => props.onLayoutChange('list')}
          >
            ☷
          </button>
        </Tooltip>
        {props.layout === 'gallery' && (
          <>
            <span className="mx-1 h-4 border-l border-border" />
            <Tooltip
              label={t`Smaller gallery cards`}
              shortcut="Mod+Alt+ArrowDown"
            >
              <button
                type="button"
                aria-label={t`Smaller gallery cards`}
                className={buttonClass}
                disabled={props.density === 0}
                onClick={() =>
                  props.onDensityChange(Math.max(0, props.density - 1))
                }
              >
                −
              </button>
            </Tooltip>
            <span className="px-1 text-[10px] text-ink-muted">
              <Trans>Size</Trans> {props.density + 1}
            </span>
            <Tooltip label={t`Larger gallery cards`} shortcut="Mod+Alt+ArrowUp">
              <button
                type="button"
                aria-label={t`Larger gallery cards`}
                className={buttonClass}
                disabled={props.density === 2}
                onClick={() =>
                  props.onDensityChange(Math.min(2, props.density + 1))
                }
              >
                +
              </button>
            </Tooltip>
          </>
        )}
        <Select
          items={[
            { value: 'recent', label: t`Newest first` },
            { value: 'oldest', label: t`Oldest first` },
            { value: 'name-asc', label: t`Name A to Z` },
            { value: 'name-desc', label: t`Name Z to A` },
          ]}
          value={props.sort}
          onValueChange={(value) => {
            if (
              value === 'recent' ||
              value === 'oldest' ||
              value === 'name-asc' ||
              value === 'name-desc'
            )
              props.onSortChange(value satisfies AssetSort)
          }}
        >
          <SelectTrigger
            aria-label={t`Sort assets`}
            className={`${inputClass} ml-auto rounded-sm px-2 py-0`}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="recent">{t`Newest first`}</SelectItem>
            <SelectItem value="oldest">{t`Oldest first`}</SelectItem>
            <SelectItem value="name-asc">{t`Name A to Z`}</SelectItem>
            <SelectItem value="name-desc">{t`Name Z to A`}</SelectItem>
          </SelectContent>
        </Select>
      </div>
      {props.layout === 'gallery' && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[10px] text-ink-muted">
          <div className="flex items-center gap-1">
            <span>
              <Trans>Image fit</Trans>
            </span>
            <Select
              items={[
                { value: 'cover', label: t`Crop` },
                { value: 'contain', label: t`Fit` },
              ]}
              value={props.fit}
              onValueChange={(value) => {
                if (value === 'cover' || value === 'contain')
                  props.onFitChange(value)
              }}
            >
              <SelectTrigger
                aria-label={t`Image fit`}
                className={`${inputClass} rounded-sm px-2 py-0`}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="cover">{t`Crop`}</SelectItem>
                <SelectItem value="contain">{t`Fit`}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          {(
            [
              ['filename', t`Filename`],
              ['dimensions', t`Dimensions`],
              ['tags', t`Tags`],
              ['prompt', t`Prompt`],
            ] as const
          ).map(([key, label]) => (
            <label key={key} className="flex items-center gap-1">
              <input
                type="checkbox"
                checked={props.overlays[key]}
                onChange={(event) =>
                  props.onOverlayChange(key, event.target.checked)
                }
              />
              {label}
            </label>
          ))}
        </div>
      )}
    </div>
  )
}
