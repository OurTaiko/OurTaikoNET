import { useCallback, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useQueries, useQuery } from '@tanstack/react-query'
import { LockSimpleIcon, PlusIcon, XIcon } from '@phosphor-icons/react'
import { api, jsonRequest } from '../api/client'
import { endpoints } from '../api/endpoints'
import type { ChartBase, Dan, DanChange, DanExam, DanInput } from '../api/types'
import { chartText } from '../chart-language'
import { chartNameQuery } from '../chart-name'
import { ChoiceSelect } from '../components/choice-select'
import { PageProblem } from '../components/page-problem'
import { SearchInput } from '../components/search-input'
import { SourceTag } from '../components/source-tag'
import { Button, buttonVariants } from '../components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'
import { Checkbox } from '../components/ui/checkbox'
import { Input } from '../components/ui/input'
import { Label } from '../components/ui/label'
import { Tabs, TabsList, TabsTrigger } from '../components/ui/tabs'
import { Textarea } from '../components/ui/textarea'
import { slotFromKey, slotKey } from '../courses'
import { danColors, danHex } from '../dan-colors'
import { danNames } from '../dan-names'
import { usePageMeta } from '../head'
import { cn } from '../lib/utils'
import { Modal, Notice } from '../notifications'
import { profileTitlesPage } from '../profile-titles'
import { chartQueries } from '../queries/charts'
import { danKeys, danQueries, invalidateDans } from '../queries/dans'
import { queryClient } from '../query/client'
import { danAddress } from '../search/catalogs'
import { useSession, type Account } from '../session'
import { SOURCE, type SourceId } from '../source'
import { danActions, nextSongSources, lockedTitle } from './rules'

const titleLanguages = ['ja', 'en', 'zh', 'ko'] as const
const examTypes = ['gauge', 'good', 'ok', 'bad', 'hits', 'score', 'combo', 'rolls'] as const
const courses = ['Easy', 'Normal', 'Hard', 'Oni', 'Edit'] as const
// The game offers 五級 (6) .. 達人 (24); 0–5 exist in the numbering only.
const danFirst = 6

function ColorSwatch({ hex }: { hex: string }) {
  return (
    <span
      aria-hidden
      className="inline-block size-3.5 shrink-0 rounded-sm border border-black/20"
      style={{ backgroundColor: hex }}
    />
  )
}

/** The heading of one part of the course form, with its place in the order. */
function StepTitle({ number, children }: { number: number; children: ReactNode }) {
  return (
    <CardTitle className="flex items-center gap-2.5 text-lg font-extrabold">
      <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-secondary text-sm text-secondary-foreground tabular-nums">
        {number}
      </span>
      {children}
    </CardTitle>
  )
}

/** Why the next song can only be of one source: said where a song is added and picked. */
function OneSource({ source }: { source: SourceId }) {
  const { t } = useTranslation()
  return (
    <p className="text-xs text-muted-foreground">
      {t('dans.oneSource', { source: t(`shell.${source}`) })}
    </p>
  )
}

// Picks one public song for a course's slot, of one of the sources it may be of.
function SongPicker({
  sources: offered,
  onPick,
  onDismiss,
}: {
  sources: SourceId[]
  onPick: (source: SourceId, chart: ChartBase) => void
  onDismiss: () => void
}) {
  const { t, i18n } = useTranslation()
  // The source used last, where it can be chosen.
  const [source, setSource] = useState(() => offered.find((id) => id === SOURCE) ?? offered[0])
  const [query, setQuery] = useState('')
  const search = useCallback((value: string) => setQuery(value), [])
  const list = useQuery(chartQueries.list({ q: query, page: 1 }, false, source))
  const result = list.data
  const error = result ? '' : (list.error?.message ?? '')
  return (
    <Modal title={t('dans.pickSong')} onDismiss={onDismiss}>
      {offered.length > 1 ? (
        <Tabs value={source} onValueChange={(value) => setSource(value as SourceId)}>
          <TabsList aria-label={t('shell.source')}>
            {offered.map((id) => (
              <TabsTrigger key={id} value={id}>
                {t(`shell.${id}`)}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      ) : (
        <OneSource source={offered[0]} />
      )}
      <SearchInput value={query} onSearch={search} onPendingChange={() => {}} />
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      {!result && !error && <p role="status">{t('dans.loading')}</p>}
      <ul
        className={cn(
          'max-h-80 space-y-2 overflow-y-auto transition-opacity',
          list.isPlaceholderData && 'opacity-60',
        )}
      >
        {result?.items.map((chart) => {
          const text = chartText(chart, i18n.resolvedLanguage)
          return (
            <li key={chart.id}>
              <button
                type="button"
                className="w-full rounded-[20px] border p-3 text-left hover:bg-accent"
                onClick={() => onPick(source, chart)}
              >
                <span className="block font-medium">{text.title}</span>
                <span className="block text-xs text-muted-foreground">
                  {[text.subtitle, chart.maker || chart.author].filter(Boolean).join(' · ')}
                </span>
              </button>
            </li>
          )
        })}
      </ul>
    </Modal>
  )
}

type SongBlock = { course: string; side: string; level: number }
type SongSlot = {
  source: SourceId
  chartId: string
  title: string
  /** The blocks the chart has; the maker must pick one (no default). */
  blocks: SongBlock[]
  course: string
  side: string
  hidden: boolean
}
type ExamRow = {
  type: DanExam['type']
  range: 'more' | 'less'
  perSong: boolean
  values: string[][]
}

const sides = ['single', 'p1', 'p2'] as const
/** Every block of the chart, Easy to Edit and single, 1P, 2P: the game plays exactly one. */
function slotBlocks(chart: ChartBase): SongBlock[] {
  return courses.flatMap((course) =>
    sides.flatMap((side) => {
      const d = chart.difficulties.find((x) => x.course === course && x.side === side)
      return d ? [{ course: d.course, side: d.side, level: d.level }] : []
    }),
  )
}

function toExamRows(exams: DanExam[], songs: number): ExamRow[] {
  return exams.map((exam) => {
    const perSong = Array.isArray(exam.value[0]) || exam.value[0] === null
    const line = (v: number[] | null) =>
      v ? [String(v[0]), v.length > 1 ? String(v[1]) : ''] : ['', '']
    return {
      type: exam.type,
      range: exam.range,
      perSong,
      values: perSong
        ? Array.from({ length: songs }, (_, i) =>
            line((exam.value as (number[] | null)[])[i] ?? null),
          )
        : [line(exam.value as number[])],
    }
  })
}

/** What a fixed course keeps of a song: which chart it is, and which of its blocks. */
const blockOf = ({ source, chartId, course, side }: DanInput['songs'][number]) => [
  source,
  chartId,
  course,
  side,
]

function fromExamRows(rows: ExamRow[], songs: number): DanExam[] {
  const line = ([red, gold]: string[]) =>
    red.trim() === '' ? null : gold.trim() === '' ? [Number(red)] : [Number(red), Number(gold)]
  return rows.map((row) => ({
    type: row.type,
    range: row.range,
    value: row.perSong
      ? Array.from({ length: songs }, (_, i) => line(row.values[i] ?? ['', '']))
      : (line(row.values[0]) ?? []),
  }))
}

export function DanEditorPage() {
  const { id } = useParams()
  // Each course is edited in a form of its own.
  return <DanEditor key={id ?? ''} id={id} />
}

function DanEditor({ id }: { id?: string }) {
  const { t, i18n } = useTranslation()
  const session = useSession<Account>()
  const navigate = useNavigate()
  const [titles, setTitles] = useState<Record<string, string>>({ ja: '' })
  const [color, setColor] = useState(0)
  const [code, setCode] = useState('')
  const [songs, setSongs] = useState<SongSlot[]>([])
  const [exams, setExams] = useState<ExamRow[]>([
    { type: 'gauge', range: 'more', perSong: false, values: [['100', '']] },
  ])
  const [rewardDan, setRewardDan] = useState('none')
  // A fixed course as it was read: its songs and conditions change only by a request, sent with
  // a reason, while the rest is saved as usual.
  const [fixed, setFixed] = useState<{ songs: DanInput['songs']; exams: DanExam[] } | null>(null)
  const [reason, setReason] = useState('')
  const [picking, setPicking] = useState(false)
  const [saveError, setError] = useState('')
  const [busy, setBusy] = useState(false)
  usePageMeta({ title: t(id ? 'dans.editHeading' : 'dans.createHeading'), noindex: true })
  // The form starts from what the server holds now, not from what an earlier page remembers, and
  // once filled it is the maker's: nothing read later is written over it.
  const [seeded, setSeeded] = useState(false)
  const read = useQuery({
    ...danQueries.detail(id ?? ''),
    enabled: !!id,
    refetchOnMount: 'always',
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const dan = read.isSuccess && read.isFetchedAfterMount ? read.data : undefined
  const mixedSources = useQuery(danQueries.list()).data?.mixedSources ?? false
  // A chart that cannot be read leaves its song with the one block the course names.
  const charts = useQueries({
    queries: (dan?.songs ?? []).map((song) => ({
      ...chartNameQuery(song.chart.source, song.chart.id),
      staleTime: 0,
    })),
  })
  if (dan && !seeded && charts.every((chart) => !chart.isPending)) {
    setSeeded(true)
    // One of a formal pack is its administrator's, who changes all of it directly.
    if (dan.fixedAt && !dan.locked)
      setFixed({
        songs: dan.songs.map((s) => ({
          source: s.chart.source,
          chartId: String(s.chart.id),
          course: s.chart.course,
          side: s.chart.side,
          hidden: s.hidden,
        })),
        // As the form gives them back, so that an untouched form changes nothing.
        exams: fromExamRows(toExamRows(dan.exams, dan.songs.length), dan.songs.length),
      })
    setTitles(dan.title)
    setColor(dan.color)
    setCode(dan.code)
    setExams(toExamRows(dan.exams, dan.songs.length))
    setRewardDan(dan.rewards.dan === undefined ? 'none' : String(dan.rewards.dan))
    setSongs(
      dan.songs.map((s, i) => {
        const chart = charts[i].data
        return {
          source: s.chart.source,
          chartId: String(s.chart.id),
          title: chartText(s, i18n.resolvedLanguage).title,
          blocks: chart
            ? slotBlocks(chart)
            : [{ course: s.chart.course, side: s.chart.side, level: s.level }],
          course: s.chart.course,
          side: s.chart.side,
          hidden: s.hidden,
        }
      }),
    )
  }
  const error = saveError || (seeded ? '' : (read.error?.message ?? ''))
  if (session.loading) return null
  if (!session.user) return <Notice>{t('dans.signInToEdit')}</Notice>
  if (dan && !danActions(dan, session.user).edit)
    return (
      <PageProblem title={t(dan.locked ? lockedTitle(dan) : 'dans.notYours')}>
        {dan.locked && <p>{t('dans.lockedExplained')}</p>}
        <Link to={danAddress(dan.id)}>{t('dans.backToCourse')}</Link>
      </PageProblem>
    )
  const nextSources = nextSongSources(
    songs.map((song) => song.source),
    mixedSources,
  )
  const asked = songs.map((s) => ({
    source: s.source,
    chartId: s.chartId,
    course: s.course,
    side: s.side,
    hidden: s.hidden,
  }))
  const askedExams = fromExamRows(exams, songs.length)
  // Whether the songs (by block, in order) or the conditions of a fixed course were changed.
  const changed =
    !!fixed &&
    (JSON.stringify(asked.map(blockOf)) !== JSON.stringify(fixed.songs.map(blockOf)) ||
      JSON.stringify(askedExams) !== JSON.stringify(fixed.exams))
  const setSongCount = (next: SongSlot[]) => {
    setSongs(next)
    setExams((rows) =>
      rows.map((row) => ({
        ...row,
        values: row.perSong
          ? Array.from({ length: next.length }, (_, i) => row.values[i] ?? ['', ''])
          : row.values,
      })),
    )
  }
  const save = async (event: FormEvent) => {
    event.preventDefault()
    if (songs.some((s) => !s.side)) {
      setError(t('dans.sideRequired'))
      return
    }
    if (changed && !reason.trim()) {
      setError(t('dans.changeReasonRequired'))
      return
    }
    setBusy(true)
    setError('')
    const body: DanInput = {
      title: Object.fromEntries(Object.entries(titles).filter(([, v]) => v.trim())),
      color,
      // Left empty, a new course draws a code and an edited one keeps its own.
      ...(code.trim() ? { code: code.trim().toUpperCase() } : {}),
      // A fixed course whose songs or conditions are asked to change keeps them as they are, with
      // the hidden songs as they were, until the request is approved.
      songs: changed && fixed ? fixed.songs : asked,
      exams: changed && fixed ? fixed.exams : askedExams,
      rewards: rewardDan === 'none' ? {} : { dan: Number(rewardDan) },
    }
    try {
      const saved = await api<Dan>(
        id ? endpoints.dan(id) : endpoints.dans,
        jsonRequest(id ? 'PUT' : 'POST', body, session.csrfToken),
      )
      if (changed && id) {
        await api<DanChange>(
          endpoints.danChanges(id),
          jsonRequest(
            'POST',
            { songs: asked, exams: askedExams, request: reason.trim() },
            session.csrfToken,
          ),
        )
        void queryClient.invalidateQueries({ queryKey: danKeys.changes() })
      }
      queryClient.setQueryData(danKeys.detail(saved.id), saved)
      void invalidateDans()
      navigate(danAddress(saved.id))
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form className="space-y-6" onSubmit={(e) => void save(e)}>
      <div className="space-y-1.5">
        <h1 className="text-4xl leading-[1.1] font-extrabold tracking-tight sm:text-5xl">
          {id ? t('dans.editHeading') : t('dans.createHeading')}
        </h1>
      </div>
      {error && <Notice>{error}</Notice>}
      {fixed && (
        <p className="flex items-start gap-2 rounded-[20px] bg-muted p-4 text-sm">
          <LockSimpleIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          {t('dans.fixedNotice')}
        </p>
      )}
      <Card className="rounded-[28px]">
        <CardHeader>
          <StepTitle number={1}>{t('dans.basics')}</StepTitle>
        </CardHeader>
        <CardContent className="grid gap-4 sm:grid-cols-2">
          {titleLanguages.map((language) => (
            <div key={language} className="space-y-2">
              <Label htmlFor={`dan-title-${language}`}>
                {t('dans.titleIn', { language: t(`dans.languages.${language}`) })}
              </Label>
              <Input
                id={`dan-title-${language}`}
                maxLength={40}
                value={titles[language] ?? ''}
                onChange={(e) => setTitles({ ...titles, [language]: e.target.value })}
              />
            </div>
          ))}
          <ChoiceSelect
            label={t('dans.color')}
            value={String(color)}
            onValueChange={(v) => setColor(Number(v))}
            prefix={<ColorSwatch hex={danHex(color)} />}
            items={danColors.map((c) => ({
              value: String(c.value),
              label: t('dans.colorNamed', { name: t(`dans.colors.${c.name}`), number: c.value }),
              icon: <ColorSwatch hex={c.hex} />,
            }))}
          />
          <div className="space-y-2">
            <Label htmlFor="dan-code">{t('dans.code')}</Label>
            <Input
              id="dan-code"
              value={code}
              maxLength={6}
              autoCapitalize="characters"
              autoComplete="off"
              spellCheck={false}
              pattern="[A-Za-z0-9]{6}"
              placeholder={id ? '' : t('dans.codePlaceholder')}
              className="font-mono uppercase tracking-[0.2em]"
              onChange={(e) => setCode(e.target.value.replace(/[^A-Za-z0-9]/g, '').toUpperCase())}
            />
            <p className="text-xs text-muted-foreground">
              {id ? t('dans.codeChange') : t('dans.codeHint')}
            </p>
          </div>
        </CardContent>
      </Card>
      <Card className="rounded-[28px]">
        <CardHeader>
          <StepTitle number={2}>{t('dans.songs')}</StepTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          {songs.map((song, i) => (
            <div key={i} className="flex flex-wrap items-center gap-3 rounded-[20px] border p-3">
              <span className="text-lg font-bold tabular-nums text-muted-foreground">{i + 1}</span>
              <span className="flex min-w-0 flex-1 basis-40 items-center gap-2">
                <span className="truncate font-medium">{song.title}</span>
                <SourceTag source={song.source} />
              </span>
              <ChoiceSelect
                label={t('dans.side')}
                value={song.side ? slotKey(song) : ''}
                onValueChange={(v) => {
                  const { course, side } = slotFromKey(v)
                  setSongs(songs.map((s, j) => (j === i ? { ...s, course, side } : s)))
                }}
                items={song.blocks.map((b) => ({
                  value: slotKey(b),
                  label: `${t(`dans.courses.${b.course as (typeof courses)[number]}`)} ★${b.level} · ${t(`dans.sides.${b.side as (typeof sides)[number]}`)}`,
                }))}
              />
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={song.hidden}
                  onCheckedChange={(v) =>
                    setSongs(songs.map((s, j) => (j === i ? { ...s, hidden: Boolean(v) } : s)))
                  }
                />
                {t('dans.hidden')}
              </label>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={t('dans.removeSong')}
                onClick={() => setSongCount(songs.filter((_, j) => j !== i))}
              >
                <XIcon aria-hidden="true" />
              </Button>
            </div>
          ))}
          {songs.length < 3 && (
            <div className="space-y-2">
              <Button type="button" variant="outline" onClick={() => setPicking(true)}>
                <PlusIcon aria-hidden="true" />
                {t('dans.addSong')}
              </Button>
              {nextSources.length === 1 && <OneSource source={nextSources[0]} />}
            </div>
          )}
        </CardContent>
      </Card>
      <Card className="rounded-[28px]">
        <CardHeader>
          <StepTitle number={3}>{t('dans.exams')}</StepTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          {exams.map((row, i) => (
            <div key={i} className="space-y-3 rounded-[20px] bg-muted p-4">
              <div className="flex flex-wrap items-center gap-3">
                <ChoiceSelect
                  label={t('dans.exam')}
                  value={row.type}
                  onValueChange={(v) =>
                    setExams(
                      exams.map((r, j) =>
                        j === i
                          ? {
                              ...r,
                              type: v as DanExam['type'],
                              perSong: v === 'gauge' ? false : r.perSong,
                              values: v === 'gauge' ? [r.values[0] ?? ['', '']] : r.values,
                            }
                          : r,
                      ),
                    )
                  }
                  items={examTypes.map((type) => ({
                    value: type,
                    label: t(`dans.examTypes.${type}`),
                  }))}
                />
                <ChoiceSelect
                  label={t('dans.range')}
                  value={row.range}
                  onValueChange={(v) =>
                    setExams(
                      exams.map((r, j) => (j === i ? { ...r, range: v as 'more' | 'less' } : r)),
                    )
                  }
                  items={(['more', 'less'] as const).map((range) => ({
                    value: range,
                    label: t(`dans.ranges.${range}`),
                  }))}
                />
                {row.type !== 'gauge' && (
                  <label className="flex items-center gap-2 text-sm">
                    <Checkbox
                      checked={row.perSong}
                      onCheckedChange={(v) =>
                        setExams(
                          exams.map((r, j) =>
                            j === i
                              ? {
                                  ...r,
                                  perSong: Boolean(v),
                                  values: v
                                    ? Array.from({ length: songs.length }, () => [
                                        ...(r.values[0] ?? ['', '']),
                                      ])
                                    : [r.values[0] ?? ['', '']],
                                }
                              : r,
                          ),
                        )
                      }
                    />
                    {t('dans.perSong')}
                  </label>
                )}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="ml-auto"
                  aria-label={t('dans.removeExam')}
                  onClick={() => setExams(exams.filter((_, j) => j !== i))}
                >
                  <XIcon aria-hidden="true" />
                </Button>
              </div>
              <div className="grid gap-2 sm:grid-cols-3">
                {row.values.map((value, k) => (
                  <div key={k} className="flex items-center gap-2">
                    {row.perSong && (
                      <span className="w-12 shrink-0 text-xs text-muted-foreground">
                        {t('dans.songNumber', { number: k + 1 })}
                      </span>
                    )}
                    <Input
                      inputMode="numeric"
                      aria-label={t('dans.red')}
                      placeholder={t('dans.red')}
                      value={value[0]}
                      onChange={(e) =>
                        setExams(
                          exams.map((r, j) =>
                            j === i
                              ? {
                                  ...r,
                                  values: r.values.map((v, m) =>
                                    m === k ? [e.target.value, v[1]] : v,
                                  ),
                                }
                              : r,
                          ),
                        )
                      }
                    />
                    <Input
                      inputMode="numeric"
                      aria-label={t('dans.gold')}
                      placeholder={t('dans.gold')}
                      value={value[1]}
                      onChange={(e) =>
                        setExams(
                          exams.map((r, j) =>
                            j === i
                              ? {
                                  ...r,
                                  values: r.values.map((v, m) =>
                                    m === k ? [v[0], e.target.value] : v,
                                  ),
                                }
                              : r,
                          ),
                        )
                      }
                    />
                  </div>
                ))}
              </div>
            </div>
          ))}
          {exams.length < 4 && (
            <Button
              type="button"
              variant="outline"
              onClick={() =>
                setExams([
                  ...exams,
                  { type: 'good', range: 'more', perSong: false, values: [['', '']] },
                ])
              }
            >
              <PlusIcon aria-hidden="true" />
              {t('dans.addExam')}
            </Button>
          )}
        </CardContent>
      </Card>
      <Card className="rounded-[28px]">
        <CardHeader>
          <StepTitle number={4}>{t('dans.rewards')}</StepTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <ChoiceSelect
            label={t('dans.rewardDanLabel')}
            value={rewardDan}
            onValueChange={setRewardDan}
            items={[
              { value: 'none', label: t('dans.noDan') },
              ...danNames.map((name, i) => ({ value: String(i), label: name })).slice(danFirst),
            ]}
          />
          <p className="text-xs text-muted-foreground">
            {t('dans.rewardDanHint')} {t('dans.rewardsByRule')}{' '}
            <a
              href={profileTitlesPage}
              target="_blank"
              rel="noopener noreferrer"
              className="underline"
            >
              {t('dans.titleCatalog')}
            </a>
          </p>
        </CardContent>
      </Card>
      {changed && (
        <Card className="rounded-[28px]">
          <CardHeader>
            <StepTitle number={5}>{t('dans.changeReason')}</StepTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            <Label htmlFor="dan-change-reason">{t('dans.changeReasonHint')}</Label>
            <Textarea
              id="dan-change-reason"
              maxLength={500}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </CardContent>
        </Card>
      )}
      {/* Stays in reach while the form scrolls; on a phone it sits above the bottom bar. */}
      <div className="sticky bottom-24 z-10 flex w-fit gap-2 rounded-full bg-card p-2 shadow-elev-2 lg:bottom-4">
        <Button type="submit" disabled={busy || songs.length === 0}>
          {changed ? t('dans.saveAndRequest') : t('dans.save')}
        </Button>
        <Link className={buttonVariants({ variant: 'ghost' })} to={id ? danAddress(id) : '/dans'}>
          {t('dans.cancel')}
        </Link>
      </div>
      {picking && (
        <SongPicker
          sources={nextSources}
          onDismiss={() => setPicking(false)}
          onPick={(source, chart) => {
            const blocks = slotBlocks(chart)
            if (blocks.length === 0) {
              setError(t('dans.noPlayableCourse'))
              setPicking(false)
              return
            }
            const text = chartText(chart, i18n.resolvedLanguage)
            // No block is chosen for the maker: the course names the one it plays.
            setSongCount([
              ...songs,
              {
                source,
                chartId: String(chart.id),
                title: text.title,
                blocks,
                course: '',
                side: '',
                hidden: false,
              },
            ])
            setPicking(false)
          }}
        />
      )}
    </form>
  )
}
