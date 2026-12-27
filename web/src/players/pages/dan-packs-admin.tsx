import { useCallback, useId, useRef, useState, type RefObject } from 'react'
import { flushSync } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  ArrowDownIcon,
  ArrowUpIcon,
  LockSimpleIcon,
  PencilSimpleIcon,
  PlusIcon,
  SortAscendingIcon,
  TrashIcon,
  WarningIcon,
  XIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from '@players/api/client'
import { Notice } from '@players/notice'
import { useSession } from '@players/session'
import { endpoints } from '@sitekit/api/endpoints'
import type { Dan, DanPack } from '@sitekit/api/types'
import { ReadProblem } from '@sitekit/components/page-problem'
import { SearchInput } from '@sitekit/components/search-input'
import { Badge } from '@sitekit/components/ui/badge'
import { Button, buttonVariants } from '@sitekit/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@sitekit/components/ui/card'
import { Checkbox } from '@sitekit/components/ui/checkbox'
import { Input } from '@sitekit/components/ui/input'
import { Label } from '@sitekit/components/ui/label'
import { Textarea } from '@sitekit/components/ui/textarea'
import { danTitle } from '@sitekit/dan-title'
import { ChartChanges } from '@sitekit/dans/chart-changes'
import { PackDate, packManager } from '@sitekit/dans/packs'
import { DanPlaque, FormalBadge } from '@sitekit/dans/parts'
import {
  givesBadges,
  maxPackDans,
  maxPackDescription,
  maxPackTitle,
  mayChangePack,
  packInput,
  packProblems,
  packRoles,
  type PackDraft,
  type PackProblem,
} from '@sitekit/dans/rules'
import { useLeaveGuard } from '@sitekit/leave-guard'
import { useNotification } from '@sitekit/notification-context'
import { danKeys, danQueries, invalidateDans } from '@sitekit/queries/dans'
import { queryClient } from '@sitekit/query/client'
import { danAddress, danMatches, danPackAddress } from '@sitekit/search/catalogs'

const packAddress = (id: string) => `${packManager}/${encodeURIComponent(id)}`

// 段位包: the packs of 段位 courses, the unpublished ones too. The managers of either source
// keep the ordinary ones; a formal one, whose courses give badges and are locked, is the
// site's administrator's alone, and the others read it here.
export function DanPacksAdminPage() {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const { manages } = packRoles(session.user)
  const read = useQuery({ ...danQueries.packs(), enabled: manages, staleTime: 0 })
  if (session.loading) return null
  if (!manages) return <Navigate to="/" replace />
  return (
    <div className="space-y-6" data-testid="dan-packs-panel">
      <header className="flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
        <div className="space-y-1">
          <h1 className="text-2xl font-extrabold tracking-tight sm:text-3xl">
            {t('danPackAdmin.heading')}
          </h1>
          <p className="max-w-[70ch] text-sm text-muted-foreground">{t('danPackAdmin.intro')}</p>
        </div>
        <Link className={buttonVariants()} to={packAddress('new')}>
          <PlusIcon aria-hidden="true" />
          {t('danPackAdmin.create')}
        </Link>
      </header>
      {read.error && !read.data && <Notice>{read.error.message}</Notice>}
      {read.data?.length === 0 && (
        <p className="py-6 text-center text-muted-foreground">{t('danPackAdmin.empty')}</p>
      )}
      <ul className="space-y-3">
        {read.data?.map((pack) => {
          const name = danTitle(pack.title, i18n.resolvedLanguage)
          const mine = mayChangePack(pack, session.user)
          return (
            <li key={pack.id} className="space-y-4 rounded-[20px] bg-card p-4 shadow-elev-1">
              <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
                <div className="min-w-0 flex-[1_1_16rem] space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <h2 className="font-bold wrap-anywhere">{name}</h2>
                    {pack.formal && <FormalBadge gives={givesBadges(pack)} />}
                    {!pack.published && (
                      <Badge variant="outline">{t('dans.packs.unpublished')}</Badge>
                    )}
                  </div>
                  <p className="text-xs text-muted-foreground">
                    {t('dans.count', { count: pack.dans.length })} ·{' '}
                    <PackDate day={pack.releasedOn} />
                  </p>
                </div>
                <Link
                  className={buttonVariants({ variant: 'outline', size: 'sm' })}
                  to={packAddress(pack.id)}
                  aria-label={t(mine ? 'danPackAdmin.editNamed' : 'danPackAdmin.viewNamed', {
                    name,
                  })}
                >
                  {mine ? (
                    <PencilSimpleIcon aria-hidden="true" />
                  ) : (
                    <LockSimpleIcon aria-hidden="true" />
                  )}
                  {t(mine ? 'danPackAdmin.edit' : 'danPackAdmin.view')}
                </Link>
              </div>
              <ChartChanges dans={pack.dans} named />
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/** Today on the visitor's own calendar, as the server writes a day. */
function today() {
  const now = new Date()
  const two = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}`
}

export function DanPackEditorPage() {
  const { id = 'new' } = useParams()
  const session = useSession()
  if (session.loading) return null
  if (!packRoles(session.user).manages) return <Navigate to="/" replace />
  if (id === 'new') return <PackEditor key="new" />
  return <OpenPack key={id} id={id} />
}

/** Reads a pack for its form. */
function OpenPack({ id }: { id: string }) {
  const { t } = useTranslation()
  // The form starts from the pack as it is now. Nothing read later is written over it, and a
  // reading that fails later does not take it away: only its own save starts it again.
  const [pack, setPack] = useState<DanPack | null>(null)
  const read = useQuery({
    ...danQueries.pack(id),
    refetchOnMount: 'always',
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  if (!pack && read.isSuccess && read.isFetchedAfterMount) setPack(read.data)
  if (pack) return <PackEditor key={pack.updatedAt} pack={pack} onSaved={setPack} />
  if (read.error && !read.isFetching)
    return (
      <ReadProblem
        error={read.error}
        missing={t('dans.packs.notFound')}
        onRetry={() => void read.refetch()}
      >
        <Link to={packManager}>{t('danPackAdmin.back')}</Link>
      </ReadProblem>
    )
  return <p role="status">{t('dans.loading')}</p>
}

const languages = ['zh', 'zh_tw', 'ja', 'en', 'ko'] as const

const draftOf = (pack?: DanPack): PackDraft =>
  pack
    ? {
        title: pack.title,
        description: pack.description,
        formal: pack.formal,
        published: pack.published,
        releasedOn: pack.releasedOn,
        dans: pack.dans,
      }
    : { title: {}, description: {}, formal: false, published: false, releasedOn: today(), dans: [] }

/** A pack's form: a new one's, or `pack`'s, which is only shown to whoever may not change it. */
function PackEditor({ pack, onSaved }: { pack?: DanPack; onSaved?: (pack: DanPack) => void }) {
  const { t, i18n } = useTranslation()
  const { confirm, notify } = useNotification()
  const navigate = useNavigate()
  const session = useSession()
  const fieldId = useId()
  const [draft, setDraft] = useState(() => draftOf(pack))
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const coursesTitle = useRef<HTMLDivElement>(null)
  const editable = !pack || mayChangePack(pack, session.user)
  const locked = busy || !editable
  const write = (change: Partial<PackDraft>) => {
    setError('')
    setDraft((current) => ({ ...current, ...change }))
  }
  const wasFormal = !!pack?.formal
  // Whether passing its courses gives badges, now and once saved.
  const gave = !!pack && givesBadges(pack)
  const gives = givesBadges(draft)
  // Every course as it is now, read since the form was opened: one of the pack may have changed,
  // or been deleted, while it is written.
  const list = useQuery({ ...danQueries.list(), refetchOnMount: 'always' })
  const courses =
    list.data && list.isFetchedAfterMount
      ? new Map(list.data.dans.map((dan) => [dan.id, dan]))
      : undefined
  const now = (dans: Dan[]) => dans.map((dan) => courses?.get(dan.id) ?? dan)
  const problems = packProblems(
    { ...draft, dans: now(draft.dans) },
    new Set(wasFormal ? pack?.dans.map((dan) => dan.id) : undefined),
    courses && new Set(courses.keys()),
  )
  const named = Object.values(draft.title).some((text) => text.trim())
  const changed = JSON.stringify(packInput(draft)) !== JSON.stringify(packInput(draftOf(pack)))
  useLeaveGuard(editable && changed)
  const missing = !named
    ? t('danPackAdmin.missing.title')
    : !draft.releasedOn
      ? t('danPackAdmin.missing.date')
      : problems.size
        ? t('danPackAdmin.missing.courses')
        : ''

  const send = async (work: () => Promise<void>) => {
    setBusy(true)
    setError('')
    try {
      await work()
    } catch (e) {
      setError((e as Error).message)
      // A course of it may be why: the one that is shows it.
      void queryClient.invalidateQueries({ queryKey: danKeys.list() })
    } finally {
      setBusy(false)
    }
  }
  const save = async () => {
    // What it does to the courses and to players, to lock them or let them go and to begin or
    // end giving badges, is said first.
    const changes = [
      draft.formal !== wasFormal && t(`danPackAdmin.confirm.${draft.formal ? 'lock' : 'unlock'}`),
      gives !== gave && t(`danPackAdmin.confirm.${gives ? 'give' : 'stop'}`),
    ].filter((change) => change !== false)
    if (changes.length) {
      const yes = await confirm({
        title: t('danPackAdmin.confirm.title'),
        message: changes.join(' '),
        confirmLabel: t('danPackAdmin.save'),
      })
      if (!yes) return
    }
    await send(async () => {
      const saved = await api<DanPack>(
        pack ? endpoints.danPack(pack.id) : endpoints.danPacks,
        jsonRequest(pack ? 'PUT' : 'POST', packInput(draft), session.csrfToken),
      )
      queryClient.setQueryData(danKeys.pack(saved.id), saved)
      void invalidateDans()
      notify(t('danPackAdmin.saved'), 'success')
      if (onSaved) onSaved(saved)
      else navigate(packAddress(saved.id), { replace: true })
    })
  }
  const remove = async () => {
    if (!pack) return
    const yes = await confirm({
      message: t(gave ? 'danPackAdmin.confirmDeleteFormal' : 'danPackAdmin.confirmDelete', {
        name: danTitle(pack.title, i18n.resolvedLanguage),
      }),
      confirmLabel: t('danPackAdmin.delete'),
      destructive: true,
    })
    if (!yes) return
    await send(async () => {
      await api(endpoints.danPack(pack.id), jsonRequest('DELETE', undefined, session.csrfToken))
      navigate(packManager, { replace: true })
      queryClient.removeQueries({ queryKey: danKeys.pack(pack.id) })
      void invalidateDans()
    })
  }

  return (
    <div className="space-y-6" data-testid="dan-pack-editor">
      <header className="space-y-2">
        <Link to={packManager} className="text-sm text-link hover:underline">
          {t('danPackAdmin.back')}
        </Link>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <h1 className="text-2xl font-extrabold tracking-tight wrap-anywhere sm:text-3xl">
            {pack ? danTitle(pack.title, i18n.resolvedLanguage) : t('danPackAdmin.create')}
          </h1>
          {wasFormal && <FormalBadge gives={gave} />}
          {pack && !pack.published && (
            <Badge variant="outline">{t('dans.packs.unpublished')}</Badge>
          )}
          {pack && (
            <Link to={danPackAddress(pack.id)} className="text-sm text-link hover:underline">
              {t('danPackAdmin.open')}
            </Link>
          )}
        </div>
      </header>
      {!editable && (
        <p className="flex items-start gap-2 rounded-[20px] bg-muted p-4 text-sm">
          <LockSimpleIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          {t('danPackAdmin.readOnly')}
        </p>
      )}
      {error && <Notice>{error}</Notice>}
      {pack && <ChartChanges dans={now(pack.dans)} named />}

      <Card className="rounded-3xl">
        <CardHeader>
          <CardTitle>{t('danPackAdmin.basics')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-5">
          <div className="grid gap-x-4 gap-y-5 md:grid-cols-2">
            {languages.map((language) => {
              const name = t(`dans.languages.${language}`)
              return (
                <div key={language} className="space-y-2">
                  <Label htmlFor={`${fieldId}-title-${language}`}>
                    {t('dans.titleIn', { language: name })}
                  </Label>
                  <Input
                    id={`${fieldId}-title-${language}`}
                    maxLength={maxPackTitle}
                    autoComplete="off"
                    disabled={locked}
                    value={draft.title[language] ?? ''}
                    onChange={(e) =>
                      write({ title: { ...draft.title, [language]: e.target.value } })
                    }
                  />
                  <Label
                    htmlFor={`${fieldId}-about-${language}`}
                    className="text-xs text-muted-foreground"
                  >
                    {t('danPackAdmin.descriptionIn', { language: name })}
                  </Label>
                  <Textarea
                    id={`${fieldId}-about-${language}`}
                    maxLength={maxPackDescription}
                    rows={2}
                    disabled={locked}
                    value={draft.description[language] ?? ''}
                    onChange={(e) =>
                      write({ description: { ...draft.description, [language]: e.target.value } })
                    }
                  />
                </div>
              )
            })}
          </div>
          <div className="space-y-2">
            <Label htmlFor={`${fieldId}-date`}>{t('dans.packs.releasedOn')}</Label>
            <Input
              id={`${fieldId}-date`}
              type="date"
              className="w-fit"
              disabled={locked}
              value={draft.releasedOn}
              onChange={(e) => write({ releasedOn: e.target.value })}
            />
            <p className="text-xs text-muted-foreground">{t('danPackAdmin.dateHint')}</p>
          </div>
          <Switch
            label={t('danPackAdmin.published')}
            hint={t('danPackAdmin.publishedHint')}
            checked={draft.published}
            disabled={locked}
            onChange={(published) => write({ published })}
          />
          <Switch
            label={t('danPackAdmin.formal')}
            hint={t(
              packRoles(session.user).formal
                ? 'danPackAdmin.formalHint'
                : 'danPackAdmin.formalAdminOnly',
            )}
            checked={draft.formal}
            disabled={locked || !packRoles(session.user).formal}
            onChange={(formal) => write({ formal })}
          />
          {draft.formal && !draft.published && (
            <p role="status" className="flex items-start gap-2 rounded-2xl bg-muted p-3 text-sm">
              <LockSimpleIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
              {t('dans.packs.lockedDraft')}
            </p>
          )}
        </CardContent>
      </Card>

      <Card className="rounded-3xl">
        <CardHeader>
          <CardTitle ref={coursesTitle} tabIndex={-1}>
            {t('danPackAdmin.courses', { n: draft.dans.length, max: maxPackDans })}
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          {draft.dans.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('danPackAdmin.noCourses')}</p>
          ) : (
            <PackCourses
              dans={now(draft.dans)}
              problems={problems}
              editable={editable}
              busy={busy}
              willFix={draft.formal}
              emptied={coursesTitle}
              onChange={(dans) => write({ dans })}
            />
          )}
        </CardContent>
      </Card>

      {editable && (
        <Card className="rounded-3xl">
          <CardHeader>
            <CardTitle>{t('danPackAdmin.addHeading')}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <AddCourses
              chosen={draft.dans}
              formal={draft.formal}
              busy={busy}
              onAdd={(dan) => write({ dans: [...draft.dans, dan] })}
            />
          </CardContent>
        </Card>
      )}

      {editable && (
        // Stays in reach while the form scrolls; on a phone it sits above the bottom bar.
        <div className="sticky bottom-24 z-10 flex w-fit max-w-full flex-wrap items-center gap-2 rounded-[28px] bg-card p-2 shadow-elev-2 lg:bottom-4">
          <Button disabled={busy || !changed || !!missing} onClick={() => void save()}>
            {t('danPackAdmin.save')}
          </Button>
          {pack && (
            <Button variant="destructive" disabled={busy} onClick={() => void remove()}>
              <TrashIcon aria-hidden="true" />
              {t('danPackAdmin.delete')}
            </Button>
          )}
          {changed && (
            <p role="status" className="px-2 text-sm text-muted-foreground">
              {missing || t('danPackAdmin.unsaved')}
            </p>
          )}
        </div>
      )}
    </div>
  )
}

/** A choice of yes or no with what it means under it. */
function Switch({
  label,
  hint,
  checked,
  disabled,
  onChange,
}: {
  label: string
  hint: string
  checked: boolean
  disabled: boolean
  onChange: (checked: boolean) => void
}) {
  const id = useId()
  return (
    <div className="flex items-start gap-3">
      <Checkbox
        id={id}
        className="mt-0.5"
        checked={checked}
        disabled={disabled}
        aria-describedby={`${id}-hint`}
        onCheckedChange={(value) => onChange(value === true)}
      />
      <div className="min-w-0 space-y-0.5">
        <Label htmlFor={id}>{label}</Label>
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {hint}
        </p>
      </div>
    </div>
  )
}

/** A course as the panel names one: its tag, name, code and maker, and what is amiss with it. */
function Named({
  dan,
  problems = [],
  willFix = false,
}: {
  dan: Dan
  problems?: PackProblem[]
  /** Saving the pack fixes the courses that are not yet. */
  willFix?: boolean
}) {
  const { t, i18n } = useTranslation()
  return (
    <span className="flex min-w-0 items-center gap-3">
      <span className="flex h-12 shrink-0">
        <DanPlaque dan={dan} size="xs" />
      </span>
      <span className="min-w-0 space-y-0.5">
        <Link
          to={danAddress(dan.id)}
          className="block font-semibold wrap-anywhere underline-offset-2 hover:underline"
        >
          {danTitle(dan.title, i18n.resolvedLanguage)}
        </Link>
        <span className="block truncate text-xs text-muted-foreground">
          <code>{dan.code}</code> · {dan.owner || t('dans.unknownOwner')}
        </span>
        {problems.map((problem) => (
          <span
            key={problem}
            className="flex items-center gap-1.5 text-xs font-medium text-destructive"
          >
            <WarningIcon className="size-3.5 shrink-0" aria-hidden="true" />
            {t(`danPackAdmin.problems.${problem}`)}
          </span>
        ))}
        {willFix && !dan.fixedAt && !problems.length && (
          <span className="block text-xs text-muted-foreground">{t('danPackAdmin.willFix')}</span>
        )}
      </span>
    </span>
  )
}

/**
 * Makes a change that moves or takes away the button that was pressed, and puts the focus on the
 * first of `next` that can have it: without it who uses the keyboard would start over from the top.
 */
function keepingFocus(change: () => void, next: () => (HTMLElement | null | undefined)[]) {
  flushSync(change)
  next()
    .find((element) => element && !element.matches(':disabled'))
    ?.focus()
}

// Where a course that stands for no 段位 sorts: after them all.
const unranked = Number.MAX_SAFE_INTEGER

function PackCourses({
  dans,
  problems,
  editable,
  busy,
  willFix,
  emptied,
  onChange,
}: {
  dans: Dan[]
  problems: Map<string, PackProblem[]>
  editable: boolean
  busy: boolean
  willFix: boolean
  /** What has the focus once the last course is out. */
  emptied: RefObject<HTMLElement | null>
  onChange: (dans: Dan[]) => void
}) {
  const { t, i18n } = useTranslation()
  const list = useRef<HTMLOListElement>(null)
  // The buttons of the course at a place: up, down, remove.
  const buttonsAt = (index: number) => [
    ...(list.current?.children[index]?.querySelectorAll('button') ?? []),
  ]
  const move = (index: number, offset: number) => {
    const next = [...dans]
    ;[next[index], next[index + offset]] = [next[index + offset], next[index]]
    keepingFocus(
      () => onChange(next),
      () => {
        const [up, down] = buttonsAt(index + offset)
        return offset < 0 ? [up, down] : [down, up]
      },
    )
  }
  const remove = (index: number) =>
    keepingFocus(
      () => onChange(dans.filter((_, i) => i !== index)),
      () => [buttonsAt(Math.min(index, dans.length - 2))[2], emptied.current],
    )
  // From the lowest 段位 up, those of none last; others keep the order they are in.
  const byRank = [...dans].sort((a, b) => (a.rewards.dan ?? unranked) - (b.rewards.dan ?? unranked))
  return (
    <>
      {editable && dans.length > 1 && (
        <Button
          size="sm"
          variant="outline"
          disabled={busy || byRank.every((dan, i) => dan === dans[i])}
          onClick={() => onChange(byRank)}
        >
          <SortAscendingIcon aria-hidden="true" />
          {t('danPackAdmin.sortByRank')}
        </Button>
      )}
      <ol ref={list} className="divide-y" data-testid="pack-courses">
        {dans.map((dan, index) => {
          const name = danTitle(dan.title, i18n.resolvedLanguage)
          return (
            <li key={dan.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-3">
              <span className="w-6 text-center text-sm text-muted-foreground tabular-nums">
                {index + 1}
              </span>
              <span className="min-w-0 flex-[1_1_12rem]">
                <Named dan={dan} problems={problems.get(dan.id)} willFix={willFix} />
              </span>
              {editable && (
                <span className="ml-auto flex items-center">
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={busy || index === 0}
                    aria-label={t('danPackAdmin.moveUp', { name })}
                    onClick={() => move(index, -1)}
                  >
                    <ArrowUpIcon aria-hidden="true" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={busy || index === dans.length - 1}
                    aria-label={t('danPackAdmin.moveDown', { name })}
                    onClick={() => move(index, 1)}
                  >
                    <ArrowDownIcon aria-hidden="true" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-destructive hover:text-destructive"
                    disabled={busy}
                    aria-label={t('danPackAdmin.remove', { name })}
                    onClick={() => remove(index)}
                  >
                    <XIcon aria-hidden="true" />
                  </Button>
                </span>
              )}
            </li>
          )
        })}
      </ol>
    </>
  )
}

const noPending = () => {}
// How many of the courses a search shows.
const foundShown = 12

function AddCourses({
  chosen,
  formal,
  busy,
  onAdd,
}: {
  chosen: Dan[]
  formal: boolean
  busy: boolean
  onAdd: (dan: Dan) => void
}) {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const read = useQuery(danQueries.list())
  const [query, setQuery] = useState('')
  const search = useCallback((value: string) => setQuery(value.trim()), [])
  const taken = new Set(chosen.map((dan) => dan.id))
  const found = (read.data?.dans ?? []).filter(
    (dan) => !taken.has(dan.id) && danMatches(dan, query, session.user?.id === dan.ownerId),
  )
  const full = chosen.length >= maxPackDans
  const list = useRef<HTMLUListElement>(null)
  const searchBox = useRef<HTMLDivElement>(null)
  // On to the course that took the place of the one added, or another that can be, or a new search.
  const add = (dan: Dan, index: number) =>
    keepingFocus(
      () => onAdd(dan),
      () => {
        const buttons = [...(list.current?.querySelectorAll('button') ?? [])]
        return [
          ...buttons.slice(index),
          ...buttons.slice(0, index).reverse(),
          searchBox.current?.querySelector('input'),
        ]
      },
    )
  return (
    <>
      <p className="text-sm text-muted-foreground">
        {t(formal ? 'danPackAdmin.addHintFormal' : 'danPackAdmin.addHint')}
      </p>
      <div ref={searchBox}>
        <SearchInput
          value={query}
          onSearch={search}
          onPendingChange={noPending}
          label={t('dans.search')}
          placeholder={t('dans.searchPlaceholder')}
        />
      </div>
      {read.error && !read.data && <Notice>{read.error.message}</Notice>}
      {full && (
        <p className="text-sm text-muted-foreground">
          {t('danPackAdmin.full', { max: maxPackDans })}
        </p>
      )}
      {read.data && found.length === 0 && (
        <p className="py-4 text-center text-sm text-muted-foreground">{t('dans.noMatch')}</p>
      )}
      <ul ref={list} className="divide-y" data-testid="pack-found">
        {found.slice(0, foundShown).map((dan, index) => {
          // Only what this course itself would bring; whether its 段位 is taken shows here too.
          const problems = packProblems({ formal, dans: [...chosen, dan] }).get(dan.id)
          return (
            <li key={dan.id} className="flex flex-wrap items-center gap-3 py-3">
              <span className="min-w-0 flex-[1_1_12rem]">
                <Named dan={dan} problems={problems} willFix={formal} />
              </span>
              <Button
                size="sm"
                variant="outline"
                disabled={busy || full || !!problems}
                aria-label={t('danPackAdmin.addNamed', {
                  name: danTitle(dan.title, i18n.resolvedLanguage),
                })}
                onClick={() => add(dan, index)}
              >
                <PlusIcon aria-hidden="true" />
                {t('danPackAdmin.add')}
              </Button>
            </li>
          )
        })}
      </ul>
      {found.length > foundShown && (
        <p className="text-xs text-muted-foreground">
          {t('danPackAdmin.moreFound', { n: found.length - foundShown })}
        </p>
      )}
    </>
  )
}
