import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { PlusIcon } from '@phosphor-icons/react'
import type { Dan } from '../api/types'
import { ChoiceSelect } from '../components/choice-select'
import { EmptyState } from '../components/empty-state'
import { PageHero } from '../components/page-hero'
import { SearchInput } from '../components/search-input'
import { Button, buttonVariants } from '../components/ui/button'
import { Skeleton } from '../components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '../components/ui/tabs'
import { danNames } from '../dan-names'
import { usePageMeta } from '../head'
import { cn } from '../lib/utils'
import { Notice } from '../notifications'
import { danQueries } from '../queries/dans'
import { danMatches } from '../search/catalogs'
import { useSession } from '../session'
import { Packs } from './packs'
import { DanCard } from './parts'

// The 段位 dojo: the packs, then every course. The game reads them from this server; passing one
// of a formal pack gives a 段位 badge. A course's maker may fix it: its songs and conditions then
// change only by a request the sources' managers approve, and only then may it be put in a pack,
// and the title managers give titles and other items for passing it (rules of kind dan_clear, kept
// with the title catalog).

const danFilters = ['all', 'formal', 'other'] as const
const danSorts = ['top', 'rank', 'new'] as const
type DanSort = (typeof danSorts)[number]

// Those of the formal packs first, then by score, the newer first among equals.
const byTop = (a: Dan, b: Dan) =>
  Number(b.formal) - Number(a.formal) || b.score - a.score || byNew(a, b)
const byNew = (a: Dan, b: Dan) => b.createdAt.localeCompare(a.createdAt)
// From the lowest rank up; courses that stand for no rank come after them all.
const byRank = (a: Dan, b: Dan) =>
  (a.rewards.dan ?? danNames.length) - (b.rewards.dan ?? danNames.length) || byTop(a, b)
const danOrders: Record<DanSort, (a: Dan, b: Dan) => number> = {
  top: byTop,
  rank: byRank,
  new: byNew,
}

const noPending = () => {}

export function DansPage() {
  const { t } = useTranslation()
  const session = useSession()
  const list = useQuery(danQueries.list())
  const dans = list.data?.dans
  // What was read before stays on show when reading it again fails.
  const error = dans ? '' : (list.error?.message ?? '')
  usePageMeta({ title: t('dans.heading'), description: t('meta.dans') })
  // What is searched and shown is in the address, so coming back from a course keeps it.
  const [params, setParams] = useSearchParams()
  const query = params.get('q') ?? ''
  const filter = danFilters.find((f) => f === params.get('show')) ?? 'all'
  const sort = danSorts.find((s) => s === params.get('sort')) ?? 'top'
  const change = useCallback(
    (name: string, value: string, standard: string) =>
      setParams(
        (current) => {
          const next = new URLSearchParams(current)
          if (value === standard) next.delete(name)
          else next.set(name, value)
          return next
        },
        { replace: true },
      ),
    [setParams],
  )
  const search = useCallback((value: string) => change('q', value.trim(), ''), [change])
  // The search of the whole site finds a course by the same words (search/catalogs).
  const shown = (dans ?? [])
    .filter((dan) => filter === 'all' || dan.formal === (filter === 'formal'))
    .filter((dan) => danMatches(dan, query, session.user?.id === dan.ownerId))
    .sort(danOrders[sort])
  // Choosing between the formal packs' courses and the others means something once there are both.
  const mixed = !!dans?.some((d) => d.formal) && !!dans?.some((d) => !d.formal)
  const narrowed = !!query.trim() || filter !== 'all'
  const create = session.user && (
    <Link className={cn(buttonVariants(), 'self-start lg:self-auto')} to="/dans/new">
      <PlusIcon aria-hidden="true" />
      {t('dans.create')}
    </Link>
  )
  return (
    <section className="space-y-6" aria-labelledby="dans-heading">
      <PageHero
        id="dans-heading"
        title={t('dans.heading')}
        note={
          !!dans?.length && (
            <span className="text-sm text-muted-foreground tabular-nums">
              {narrowed
                ? t('dans.countOf', { shown: shown.length, count: dans.length })
                : t('dans.count', { count: dans.length })}
            </span>
          )
        }
        actions={create}
      />
      <Packs />
      <section className="space-y-4" aria-labelledby="dans-all-heading">
        <h2 id="dans-all-heading" className="text-2xl font-extrabold tracking-tight">
          {t('dans.allHeading')}
        </h2>
        {!!dans?.length && (
          <div className="flex flex-wrap items-center gap-3">
            {/* A row of its own on a phone, where the choices beside it would squeeze it. */}
            <div className="flex min-w-0 basis-full sm:flex-1 sm:basis-64">
              <SearchInput
                value={query}
                onSearch={search}
                onPendingChange={noPending}
                label={t('dans.search')}
                placeholder={t('dans.searchPlaceholder')}
              />
            </div>
            {mixed && (
              <Tabs value={filter} onValueChange={(value) => change('show', String(value), 'all')}>
                <TabsList aria-label={t('dans.show')}>
                  {danFilters.map((id) => (
                    <TabsTrigger key={id} value={id}>
                      {t(`dans.filters.${id}`)}
                    </TabsTrigger>
                  ))}
                </TabsList>
              </Tabs>
            )}
            <ChoiceSelect
              label={t('dans.sort')}
              value={sort}
              onValueChange={(value) => change('sort', value, 'top')}
              items={danSorts.map((id) => ({ value: id, label: t(`dans.sorts.${id}`) }))}
            />
          </div>
        )}
        {error && <Notice>{error}</Notice>}
        {!dans && !error && (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2 2xl:grid-cols-3" role="status">
            <span className="sr-only">{t('dans.loading')}</span>
            {[0, 1, 2, 3].map((i) => (
              <Skeleton key={i} className="h-56 rounded-[20px]" />
            ))}
          </div>
        )}
        {dans?.length === 0 && <EmptyState title={t('dans.empty')}>{create}</EmptyState>}
        {!!dans?.length && shown.length === 0 && (
          <EmptyState title={t('dans.noMatch')}>
            <Button variant="outline" onClick={() => setParams({}, { replace: true })}>
              {t('dans.showAll')}
            </Button>
          </EmptyState>
        )}
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 2xl:grid-cols-3">
          {shown.map((dan) => (
            <DanCard key={dan.id} dan={dan} />
          ))}
        </div>
      </section>
    </section>
  )
}
