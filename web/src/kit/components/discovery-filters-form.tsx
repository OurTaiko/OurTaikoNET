import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  dimensions,
  noDiscoveryFilters,
  playedStates,
  ranges,
  recents,
  validRange,
  type DiscoveryFilters,
  type Range,
} from '../discovery-filters'
import { useSession } from '../session'
import { ChoiceSelect } from './choice-select'
import { Button } from './ui/button'
import { Input } from './ui/input'

type Props = { filters: DiscoveryFilters; onChange: (next: DiscoveryFilters) => void }

const names = Object.keys(noDiscoveryFilters) as (keyof DiscoveryFilters)[]

// Back/forward and clearing the library reset the draft. Other filters stay independent.
export function DiscoveryFiltersForm({ filters, onChange }: Props) {
  const values = Object.fromEntries(names.map((name) => [name, filters[name]])) as DiscoveryFilters
  return <Draft key={JSON.stringify(values)} filters={values} onChange={onChange} />
}

// The ranges with decimals say so in one message each; seconds and notes share one.
const invalidKey = {
  Constant: 'discovery.invalidConstant',
  Bpm: 'discovery.invalidBpm',
  Duration: 'discovery.invalidWhole',
  Notes: 'discovery.invalidWhole',
} as const satisfies Record<Range, string>

function Draft({ filters, onChange }: Props) {
  const { t } = useTranslation()
  const { user } = useSession()
  const [draft, setDraft] = useState(filters)
  const id = useId()
  const titles: Record<Range, string> = {
    Constant: t('constants.main'),
    Bpm: 'BPM',
    Duration: t('discovery.duration'),
    Notes: t('discovery.notes'),
  }
  const invalid = ranges.filter(
    (name) => !validRange(name, draft[`min${name}`], draft[`max${name}`]),
  )
  const dirty = names.some((name) => draft[name] !== filters[name])
  const inUse = Object.values(filters).some(Boolean)
  return (
    <form
      className="flex flex-wrap items-end gap-x-4 gap-y-3 border-t border-border/70 pt-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (!invalid.length && dirty) onChange(draft)
      }}
    >
      {ranges.map((name) => {
        const title = titles[name]
        const error = invalid.includes(name)
        return (
          <fieldset key={name} className="w-full min-w-0 sm:w-56">
            <legend className="mb-1.5 text-sm font-semibold">{title}</legend>
            <div className="flex items-center gap-2">
              {(['min', 'max'] as const).map((side) => {
                const key = `${side}${name}` as const
                return (
                  <label className="flex flex-1 min-w-0 items-center gap-2" key={key}>
                    {side === 'max' && (
                      <span aria-hidden="true" className="text-muted-foreground">
                        –
                      </span>
                    )}
                    <span className="sr-only">
                      {title} {t(`discovery.${side}`)}
                    </span>
                    <Input
                      type="text"
                      inputMode={name === 'Duration' || name === 'Notes' ? 'numeric' : 'decimal'}
                      name={key}
                      autoComplete="off"
                      aria-invalid={error}
                      aria-describedby={error ? id + name : undefined}
                      className="h-9 rounded-xl tabular-nums"
                      placeholder={t(`discovery.${side}`)}
                      value={draft[key]}
                      onChange={(event) =>
                        setDraft({ ...draft, [key]: event.target.value.trim().replace(',', '.') })
                      }
                    />
                  </label>
                )
              })}
            </div>
          </fieldset>
        )
      })}
      <ChoiceSelect
        label={t('discovery.focus')}
        value={draft.focus}
        items={[
          { value: '', label: t('discovery.any') },
          ...dimensions.map((value) => ({ value, label: t(`constants.${value}`) })),
        ]}
        onValueChange={(focus) => setDraft({ ...draft, focus })}
      />
      <ChoiceSelect
        label={t('discovery.recent')}
        value={draft.recent}
        items={[
          { value: '', label: t('discovery.anyTime') },
          ...recents.map((value) => ({ value, label: t(`discovery.recents.${value}`) })),
        ]}
        onValueChange={(recent) => setDraft({ ...draft, recent })}
      />
      {/* The player's own plays: asked of the server only for someone signed in. */}
      {user && (
        <ChoiceSelect
          label={t('discovery.played')}
          value={draft.played}
          items={[
            { value: '', label: t('discovery.anyPlayed') },
            ...playedStates.map((value) => ({
              value,
              label: t(`discovery.playedStates.${value}`),
            })),
          ]}
          onValueChange={(played) => setDraft({ ...draft, played })}
        />
      )}
      {user && (
        <ChoiceSelect
          label={t('discovery.makers')}
          value={draft.following}
          items={[
            { value: '', label: t('discovery.anyMaker') },
            { value: 'yes', label: t('discovery.followedMakers') },
          ]}
          onValueChange={(following) => setDraft({ ...draft, following })}
        />
      )}
      <div className="flex flex-wrap items-center gap-1">
        <Button type="submit" size="sm" disabled={!dirty || !!invalid.length}>
          {t('discovery.apply')}
        </Button>
        {(dirty || inUse) && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              setDraft(noDiscoveryFilters)
              if (inUse) onChange(noDiscoveryFilters)
            }}
          >
            {t('messages.reset')}
          </Button>
        )}
      </div>
      {invalid.map((name) => (
        <p key={name} role="alert" id={id + name} className="w-full text-sm text-destructive">
          {titles[name]}: {t(invalidKey[name])}
        </p>
      ))}
      <p className="w-full text-xs leading-relaxed text-muted-foreground">{t('discovery.hint')}</p>
    </form>
  )
}
