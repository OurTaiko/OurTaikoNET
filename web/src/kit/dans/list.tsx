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
import { danNames } from '../dan-names'
import { usePageMeta } from '../head'
import { cn } from '../lib/utils'
import { Notice } from '../notifications'
import { danQueries } from '../queries/dans'
import { danMatches } from '../search/catalogs'
import { useSession } from '../session'
import { Packs } from './packs'
import { DanCard } from './parts'
import { outsidePacks } from './rules'

// The 段位 dojo: the packs, then the courses that are in none. The game reads them from this server; passing one
// of a formal pack gives a 段位 badge. A course's maker may fix it: its songs and conditions then
// change only by a request the sources' managers approve, and only then may it be put in a pack,
// and the title managers give titles and other items for passing it (rules of kind dan_clear, kept
// with the title catalog).

const danSorts = ['top', 'rank', 'new'] as const
type DanSort = (typeof danSorts)[number]

// By score, the newer first among equals.
const byTop = (a: Dan, b: Dan) => b.score - a.score || byNew(a, b)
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
  const listed = outsidePacks(dans ?? [])
  // The search of the whole site finds a course by the same words (search/catalogs).
  const shown = listed
    .filter((dan) => danMatches(dan, query, session.user?.id === dan.ownerId))
    .sort(danOrders[sort])
  const create = session.user && (
    <Link className={cn(buttonVariants(), 'self-start lg:self-auto')} to="/dans/new">
      <PlusIcon aria-hidden="true" />
      {t('dans.create')}
    </Link>
  )
  return (
    <section className="space-y-6" aria-labelledby="dans-heading">
      <PageHero id="dans-heading" title={t('dans.heading')} actions={create} />
      <Packs />
      {/* Nothing to list once every course is in a pack. */}
      {(!dans?.length || !!listed.length) && (
        <section className="space-y-4" aria-labelledby="dans-all-heading">
          <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <h2 id="dans-all-heading" className="text-2xl font-extrabold tracking-tight">
              {t(listed.length === dans?.length ? 'dans.allHeading' : 'dans.otherHeading')}
            </h2>
            {!!listed.length && (
              <span className="text-sm text-muted-foreground tabular-nums">
                {query.trim()
                  ? t('dans.countOf', { shown: shown.length, count: listed.length })
                  : t('dans.count', { count: listed.length })}
              </span>
            )}
          </div>
          {!!listed.length && (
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
          {!!listed.length && shown.length === 0 && (
            <EmptyState title={t('dans.noMatch')}>
              <Button variant="outline" onClick={() => search('')}>
                {t('messages.clearSearch')}
              </Button>
            </EmptyState>
          )}
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2 2xl:grid-cols-3">
            {shown.map((dan) => (
              <DanCard key={dan.id} dan={dan} />
            ))}
          </div>
        </section>
      )}
    </section>
  )
}
