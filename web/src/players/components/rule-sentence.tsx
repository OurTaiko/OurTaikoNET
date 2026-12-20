// A rule's conditions written as one sentence with its choices in it ("当玩家 通关 了 Fanmade
// 曲源的《…》，难度 魔王或里魔王，就得到 …"), and the form behind it. The sentence is a translation with
// the choices as [marks], so each language keeps its own word order. The song and the 段位 course
// are found by name; an address or an ID pasted is taken as it is.
import { Fragment, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { CaretDownIcon, MagnifyingGlassIcon } from '@phosphor-icons/react'
import { api } from '@players/api/client'
import type { RewardRule, RuleCategories, RuleCondition } from '@players/api/types'
import { sourceApi } from '@players/components/song-tile'
import {
  battleStageOf,
  categoryName,
  chartIdOf,
  courseNames,
  danVerdicts,
  defaultBattleSeries,
  isBattleSeries,
  ruleCourses,
  ruleKinds,
  ruleSources,
} from '@players/reward-rules'
import type { ChartBase, ChartList, Dan } from '@sitekit/api/types'
import { chartText } from '@sitekit/chart-language'
import { SearchInput } from '@sitekit/components/search-input'
import { danTitle } from '@sitekit/dan-title'
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '@sitekit/components/ui/dropdown-menu'
import { cn } from '@sitekit/lib/utils'
import { Modal } from '@sitekit/notifications'

type Kind = RewardRule['kind']
type SourceId = (typeof ruleSources)[number]

/** What the sentence is filled in with. A song or a course is kept with its name, to show. */
export type RuleForm = {
  kind: Kind
  source: SourceId
  chart: { id: string; name: string } | null
  dan: { id: string; name: string } | null
  /** '': the source's first category. */
  category: string
  /** The courses that count, from the lowest. None, or all of them: any course. */
  courses: string[]
  clear: string
  count: string
  /** A battle_boss rule's 演奏バトル series and stage, as typed. */
  series: string
  stage: string
}

export const blankRule: RuleForm = {
  kind: 'chart_clear',
  source: 'fanmade',
  chart: null,
  dan: null,
  category: '',
  courses: [],
  clear: '1',
  count: '',
  series: defaultBattleSeries,
  stage: '',
}

/** The form filled in with a rule, to change it. */
export const ruleFormOf = (rule: RewardRule, language: string): RuleForm => ({
  kind: rule.kind,
  source: rule.source ?? 'fanmade',
  chart: rule.chartId
    ? {
        id: rule.chartId,
        name: (rule.chart && chartText(rule.chart, language).title) || rule.chartId,
      }
    : null,
  dan: rule.danId
    ? { id: rule.danId, name: (rule.dan && danTitle(rule.dan.title, language)) || rule.danId }
    : null,
  category: rule.category ?? '',
  courses: rule.courses,
  clear: String(rule.clear ?? 1),
  count: rule.count === null ? '' : String(rule.count),
  series: rule.series ?? defaultBattleSeries,
  stage: rule.stage === null ? '' : String(rule.stage),
})

/**
 * The form filled in with the conditions of an earlier grant, to ask for them again. The
 * conditions carry no names: a song or a course shows by its ID.
 */
export const ruleFormOfCondition = (condition: RuleCondition): RuleForm => ({
  ...blankRule,
  kind: condition.kind,
  source: condition.source ?? blankRule.source,
  chart: condition.chartId ? { id: condition.chartId, name: condition.chartId } : null,
  dan: condition.danId ? { id: condition.danId, name: condition.danId } : null,
  category: condition.category ?? '',
  courses: ruleCourses.filter((course) => condition.courses?.includes(course)),
  clear: String(condition.clear ?? 1),
  count: condition.count === undefined ? '' : String(condition.count),
  series: condition.series ?? blankRule.series,
  stage: condition.stage === undefined ? '' : String(condition.stage),
})

/**
 * The conditions a form stands for, as the backend takes them, or what is still missing: a song,
 * a course, a count, a series, a stage.
 */
export function conditionOf(
  form: RuleForm,
  categories: RuleCategories,
):
  | { condition: RuleCondition; missing: null }
  | { condition: null; missing: 'chart' | 'dan' | 'count' | 'category' | 'series' | 'stage' } {
  if (form.kind === 'battle_boss') {
    const stage = battleStageOf(form.stage)
    if (!isBattleSeries(form.series)) return { condition: null, missing: 'series' }
    if (stage === null) return { condition: null, missing: 'stage' }
    return { condition: { kind: form.kind, series: form.series, stage }, missing: null }
  }
  const plays = form.kind === 'chart_clear' || form.kind === 'category_clear'
  const condition: RuleCondition = { kind: form.kind }
  if (plays || form.kind === 'dan_clear') condition.source = form.source
  if (form.kind === 'chart_clear') {
    if (!form.chart) return { condition: null, missing: 'chart' }
    condition.chartId = form.chart.id
  }
  if (form.kind === 'dan_clear') {
    if (!form.dan) return { condition: null, missing: 'dan' }
    condition.danId = form.dan.id
    condition.clear = Math.min(Math.max(Number(form.clear) || 1, 1), 6)
  }
  if (form.kind === 'category_clear') {
    const category = form.category || categories[form.source]?.[0]
    if (!category) return { condition: null, missing: 'category' }
    condition.category = category
  }
  if (plays) {
    // A crown, 1–3: what a 段位 verdict left in the form counts as a clear.
    condition.clear = Math.min(Math.max(Number(form.clear) || 1, 1), 3)
    if (!anyCourse(form.courses)) condition.courses = form.courses
  }
  const count = Number(form.count)
  const counted = form.count.trim() !== ''
  if (counted && !(Number.isInteger(count) && count >= 1 && count <= 100000))
    return { condition: null, missing: 'count' }
  if (form.kind === 'charts_uploaded') {
    if (!counted) return { condition: null, missing: 'count' }
    condition.count = count
  }
  if (form.kind === 'category_clear' && counted) condition.count = count
  return { condition, missing: null }
}

/** Whether courses chosen are any course: none of them, or every one. */
const anyCourse = (courses: readonly string[]) =>
  courses.length === 0 || ruleCourses.every((course) => courses.includes(course))

const slot =
  'inline-flex min-h-11 max-w-full items-center gap-1.5 rounded-xl bg-secondary px-3.5 align-middle font-bold text-secondary-foreground outline-none focus-visible:ring-3 focus-visible:ring-ring/50'

/** A choice in the sentence: the words chosen, which open the others. */
function Choice({
  label,
  value,
  onChange,
  options,
}: {
  label: string
  value: string
  onChange: (value: string) => void
  options: { value: string; label: string }[]
}) {
  return (
    <span className={cn(slot, 'relative pr-2')}>
      <span className="truncate">{options.find((o) => o.value === value)?.label ?? value}</span>
      <CaretDownIcon aria-hidden="true" weight="bold" className="size-4 shrink-0" />
      <select
        aria-label={label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="absolute inset-0 size-full cursor-pointer rounded-xl opacity-0"
      >
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
    </span>
  )
}

/** The courses that count, in the sentence: the ones chosen, which open the five to tick. */
function CourseChoice({
  value,
  onChange,
}: {
  value: string[]
  onChange: (courses: string[]) => void
}) {
  const { t, i18n } = useTranslation()
  const words = anyCourse(value)
    ? t('rules.anyCourse')
    : courseNames(value, t, i18n.resolvedLanguage ?? 'zh-Hans')
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button
            type="button"
            aria-label={`${t('rules.course')}: ${words}`}
            className={cn(slot, 'pr-2')}
          />
        }
      >
        <span className="truncate">{words}</span>
        <CaretDownIcon aria-hidden="true" weight="bold" className="size-4 shrink-0" />
      </DropdownMenuTrigger>
      <DropdownMenuContent className="w-auto min-w-56">
        <DropdownMenuGroup>
          <DropdownMenuLabel>{t('rules.coursesHint')}</DropdownMenuLabel>
          {ruleCourses.map((course) => (
            <DropdownMenuCheckboxItem
              key={course}
              checked={value.includes(course)}
              onCheckedChange={(checked) =>
                onChange(ruleCourses.filter((c) => (c === course ? checked : value.includes(c))))
              }
            >
              {t(`courses.${course}`)}
            </DropdownMenuCheckboxItem>
          ))}
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** A number typed in the sentence. */
function Count({
  label,
  value,
  onChange,
  placeholder,
}: {
  label: string
  value: string
  onChange: (value: string) => void
  placeholder?: string
}) {
  return (
    <input
      aria-label={label}
      className={cn(slot, 'w-28 text-center placeholder:font-medium placeholder:opacity-70')}
      inputMode="numeric"
      value={value}
      placeholder={placeholder}
      onChange={(e) => onChange(e.target.value.replace(/\D/g, '').slice(0, 6))}
    />
  )
}

/** A 演奏バトル series' id typed in the sentence: only what an id may have is taken. */
function SeriesId({
  label,
  value,
  onChange,
}: {
  label: string
  value: string
  onChange: (value: string) => void
}) {
  return (
    <input
      aria-label={label}
      className={cn(slot, 'w-48 text-center font-mono')}
      autoCapitalize="none"
      autoCorrect="off"
      spellCheck={false}
      value={value}
      onChange={(e) =>
        onChange(
          e.target.value
            .toLowerCase()
            .replace(/[^a-z0-9_]/g, '')
            .slice(0, 32),
        )
      }
    />
  )
}

/** Something found by name: the words chosen, or what to choose, which open the search. */
function Found({
  empty,
  chosen,
  onOpen,
}: {
  empty: string
  chosen: string | null
  onOpen: () => void
}) {
  return (
    <button
      type="button"
      onClick={onOpen}
      className={cn(
        slot,
        'text-left',
        !chosen && 'bg-card text-secondary-foreground ring-2 ring-primary ring-inset',
      )}
    >
      {!chosen && <MagnifyingGlassIcon aria-hidden="true" weight="bold" className="size-5" />}
      <span className="truncate">{chosen ?? empty}</span>
    </button>
  )
}

const row =
  'flex min-h-14 w-full items-center gap-3 rounded-xl px-3 py-2 text-left outline-none hover:bg-accent focus-visible:bg-accent'

/** Finds a published song of a source by its name; a pasted address or ID is offered as it is. */
function ChartSearch({
  source,
  onChoose,
  onDismiss,
}: {
  source: SourceId
  onChoose: (chart: { id: string; name: string }) => void
  onDismiss: () => void
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  const [text, setText] = useState('')
  const [typing, setTyping] = useState(false)
  const pasted = /[0-9a-f]{32}/.test(text) ? chartIdOf(text) : ''
  const found = useQuery({
    queryKey: [source, 'reward-rule-charts', text],
    queryFn: ({ signal }) =>
      api<ChartList>(
        `${sourceApi(source)}/charts?q=${encodeURIComponent(pasted ? '' : text)}&pageSize=8`,
        { signal },
      ),
    enabled: !pasted,
  })
  const name = (chart: ChartBase) => chartText(chart, language).title || chart.id
  return (
    <Modal title={t('rules.findChart', { source: t(`shell.${source}`) })} onDismiss={onDismiss}>
      <div className="space-y-3">
        <SearchInput
          value={text}
          onSearch={setText}
          onPendingChange={setTyping}
          label={t('rules.findChartLabel')}
          placeholder={t('rules.findChartPlaceholder')}
        />
        {pasted ? (
          <button
            type="button"
            className={row}
            onClick={() => onChoose({ id: pasted, name: pasted })}
          >
            <span className="min-w-0">
              <span className="block font-medium">{t('rules.usePasted')}</span>
              <code className="block truncate text-xs text-muted-foreground">{pasted}</code>
            </span>
          </button>
        ) : found.error ? (
          <p className="text-sm text-destructive">{found.error.message}</p>
        ) : found.data && found.data.items.length === 0 ? (
          <p className="py-6 text-center text-sm text-muted-foreground">{t('rules.noChart')}</p>
        ) : (
          <ul className={cn('space-y-1', (typing || found.isFetching) && 'opacity-60')}>
            {(found.data?.items ?? []).map((chart) => (
              <li key={chart.id}>
                <button
                  type="button"
                  className={row}
                  onClick={() => onChoose({ id: chart.id, name: name(chart) })}
                >
                  <span className="min-w-0">
                    <span className="block truncate font-medium">{name(chart)}</span>
                    <span className="block truncate text-xs text-muted-foreground">
                      {chartText(chart, language).subtitle || chart.id}
                    </span>
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
        <p className="text-xs text-muted-foreground">{t('rules.findChartHint')}</p>
      </div>
    </Modal>
  )
}

/** Finds a 段位 course of a source by its name or code: only a fixed one can be named by a rule. */
function DanSearch({
  source,
  onChoose,
  onDismiss,
}: {
  source: SourceId
  onChoose: (dan: { id: string; name: string }) => void
  onDismiss: () => void
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  const [text, setText] = useState('')
  const [typing, setTyping] = useState(false)
  const read = useQuery({
    queryKey: [source, 'reward-rule-dans'],
    queryFn: ({ signal }) =>
      api<{ dans: Dan[] }>(`${sourceApi(source)}/dans`, { signal }).then((a) => a.dans),
  })
  const words = text.trim().toLowerCase()
  const pasted = /[0-9a-f]{32}/.test(text) ? chartIdOf(text) : ''
  const fixed = (read.data ?? []).filter(
    (dan) =>
      dan.fixedAt !== null &&
      (!words ||
        dan.code.toLowerCase().includes(words) ||
        Object.values(dan.title).some((name) => name.toLowerCase().includes(words))),
  )
  return (
    <Modal title={t('rules.findDan', { source: t(`shell.${source}`) })} onDismiss={onDismiss}>
      <div className="space-y-3">
        <SearchInput
          value={text}
          onSearch={setText}
          onPendingChange={setTyping}
          label={t('rules.findDanLabel')}
          placeholder={t('rules.findDanPlaceholder')}
        />
        {pasted ? (
          <button
            type="button"
            className={row}
            onClick={() => onChoose({ id: pasted, name: pasted })}
          >
            <span className="min-w-0">
              <span className="block font-medium">{t('rules.usePasted')}</span>
              <code className="block truncate text-xs text-muted-foreground">{pasted}</code>
            </span>
          </button>
        ) : read.error ? (
          <p className="text-sm text-destructive">{read.error.message}</p>
        ) : read.data && fixed.length === 0 ? (
          <p className="py-6 text-center text-sm text-muted-foreground">{t('rules.noDan')}</p>
        ) : (
          <ul className={cn('max-h-80 space-y-1 overflow-y-auto', typing && 'opacity-60')}>
            {fixed.map((dan) => (
              <li key={dan.id}>
                <button
                  type="button"
                  className={row}
                  onClick={() => onChoose({ id: dan.id, name: danTitle(dan.title, language) })}
                >
                  <span className="min-w-0">
                    <span className="block truncate font-medium">
                      {danTitle(dan.title, language)}
                    </span>
                    <span className="block text-xs text-muted-foreground">{dan.code}</span>
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
        <p className="text-xs text-muted-foreground">{t('rules.danHint')}</p>
      </div>
    </Modal>
  )
}

/** The kinds of condition, to choose one: each in a few words with what it asks. */
export function RuleKinds({
  value,
  onChange,
  labelledBy,
}: {
  value: Kind
  onChange: (kind: Kind) => void
  labelledBy: string
}) {
  const { t } = useTranslation()
  return (
    <div role="radiogroup" aria-labelledby={labelledBy} className="flex flex-col gap-1.5">
      {ruleKinds.map((kind) => (
        <button
          key={kind}
          type="button"
          role="radio"
          aria-checked={kind === value}
          onClick={() => onChange(kind)}
          className={cn(
            'flex min-h-14 flex-col gap-0.5 rounded-2xl border-2 border-transparent px-3.5 py-2.5 text-left outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50',
            kind === value && 'border-primary bg-secondary/60 hover:bg-secondary/60',
          )}
        >
          <span className={cn('font-medium', kind === value && 'font-semibold')}>
            {t(`rules.kinds.${kind}`)}
          </span>
          <span className="text-xs text-muted-foreground">{t(`rules.kindHints.${kind}`)}</span>
        </button>
      ))}
    </div>
  )
}

/**
 * The sentence of a form. `item` is what the rule gives, by name; without it the sentence only
 * says who (an audience of a grant: "the players who …").
 */
export function RuleSentence({
  form,
  onChange,
  categories,
  item,
  className,
}: {
  form: RuleForm
  onChange: (form: RuleForm) => void
  categories: RuleCategories
  item?: string
  className?: string
}) {
  const { t } = useTranslation()
  const [finding, setFinding] = useState<'chart' | 'dan' | null>(null)
  const set = (change: Partial<RuleForm>) => onChange({ ...form, ...change })
  const sourceCategories = categories[form.source] ?? []
  const slots: Record<string, ReactNode> = {
    item: <strong className="font-bold">{item}</strong>,
    source: (
      <Choice
        label={t('rules.source')}
        value={form.source}
        // A song, a course and a category are their source's: another source, none chosen.
        onChange={(source) =>
          set({ source: source as SourceId, chart: null, dan: null, category: '' })
        }
        options={ruleSources.map((source) => ({ value: source, label: t(`shell.${source}`) }))}
      />
    ),
    clear: (
      <Choice
        label={t('rules.clear')}
        value={['1', '2', '3'].includes(form.clear) ? form.clear : '1'}
        onChange={(clear) => set({ clear })}
        options={(['1', '2', '3'] as const).map((clear) => ({
          value: clear,
          label: t(`rules.clears.${clear}`),
        }))}
      />
    ),
    verdict: (
      <Choice
        label={t('rules.verdict')}
        value={danVerdicts.find((v) => v === form.clear) ?? '1'}
        onChange={(clear) => set({ clear })}
        options={danVerdicts.map((v) => ({ value: v, label: t(`rules.verdicts.${v}`) }))}
      />
    ),
    course: <CourseChoice value={form.courses} onChange={(courses) => set({ courses })} />,
    category: (
      <Choice
        label={t('rules.category')}
        value={form.category || sourceCategories[0] || ''}
        onChange={(category) => set({ category })}
        options={sourceCategories.map((category) => ({
          value: category,
          label: categoryName(t, form.source, category),
        }))}
      />
    ),
    count: (
      <Count
        label={t('rules.count')}
        value={form.count}
        onChange={(count) => set({ count })}
        placeholder={form.kind === 'category_clear' ? t('rules.countEvery') : t('rules.countAsk')}
      />
    ),
    series: (
      <SeriesId
        label={t('rules.series')}
        value={form.series}
        onChange={(series) => set({ series })}
      />
    ),
    stage: (
      <Count
        label={t('rules.stage')}
        value={form.stage}
        onChange={(stage) => set({ stage: stage.slice(0, 2) })}
        placeholder={t('rules.stageAsk')}
      />
    ),
    chart: (
      <Found
        empty={t('rules.chooseChart')}
        chosen={form.chart && t('rules.chartNamed', { title: form.chart.name })}
        onOpen={() => setFinding('chart')}
      />
    ),
    dan: (
      <Found
        empty={t('rules.chooseDan')}
        chosen={form.dan && t('rules.chartNamed', { title: form.dan.name })}
        onOpen={() => setFinding('dan')}
      />
    ),
  }
  const template = t(`rules.sentence.${item === undefined ? 'who' : 'gives'}.${form.kind}`)
  return (
    <>
      <p className={cn('text-2xl leading-[2.3] font-semibold sm:text-[1.7rem]', className)}>
        {template.split(/(\[[a-z]+\])/).map((piece, n) => {
          const mark = /^\[([a-z]+)\]$/.exec(piece)?.[1]
          return <Fragment key={n}>{mark ? (slots[mark] ?? null) : piece}</Fragment>
        })}
      </p>
      {finding === 'chart' && (
        <ChartSearch
          source={form.source}
          onDismiss={() => setFinding(null)}
          onChoose={(chart) => {
            set({ chart })
            setFinding(null)
          }}
        />
      )}
      {finding === 'dan' && (
        <DanSearch
          source={form.source}
          onDismiss={() => setFinding(null)}
          onChoose={(dan) => {
            set({ dan })
            setFinding(null)
          }}
        />
      )}
    </>
  )
}
