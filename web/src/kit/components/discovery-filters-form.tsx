import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { dimensions, ranges, validRange, type DiscoveryFilters } from '../discovery-filters'
import { ChoiceSelect } from './choice-select'
import { Button } from './ui/button'
import { Input } from './ui/input'

type Props = { filters: DiscoveryFilters; onChange: (next: DiscoveryFilters) => void }

// Back/forward and clearing the library reset the draft. Other filters stay independent.
export function DiscoveryFiltersForm({ filters, onChange }: Props) {
  const { minConstant, maxConstant, minBpm, maxBpm, focus } = filters
  const values = { minConstant, maxConstant, minBpm, maxBpm, focus }
  return <Draft key={JSON.stringify(values)} filters={values} onChange={onChange} />
}

function Draft({ filters, onChange }: Props) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState(filters)
  const id = useId()
  const invalid = ranges.filter(
    (name) => !validRange(name, draft[`min${name}`], draft[`max${name}`]),
  )
  const dirty = Object.entries(filters).some(
    ([key, value]) => draft[key as keyof DiscoveryFilters] !== value,
  )
  return (
    <form
      className="flex flex-wrap items-end gap-x-4 gap-y-3 border-t border-border/70 pt-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (!invalid.length && dirty) onChange(draft)
      }}
    >
      {ranges.map((name) => {
        const title = name === 'Constant' ? t('constants.main') : 'BPM'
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
                      inputMode="decimal"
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
      <div className="flex flex-wrap items-center gap-1">
        <Button type="submit" size="sm" disabled={!dirty || !!invalid.length}>
          {t('discovery.apply')}
        </Button>
        {(dirty || Object.values(filters).some(Boolean)) && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              const clear = { minConstant: '', maxConstant: '', minBpm: '', maxBpm: '', focus: '' }
              setDraft(clear)
              if (Object.values(filters).some(Boolean)) onChange(clear)
            }}
          >
            {t('messages.reset')}
          </Button>
        )}
      </div>
      {invalid.map((name) => (
        <p key={name} role="alert" id={id + name} className="w-full text-sm text-destructive">
          {t(`discovery.invalid${name}`)}
        </p>
      ))}
      <p className="w-full text-xs leading-relaxed text-muted-foreground">{t('discovery.hint')}</p>
    </form>
  )
}
