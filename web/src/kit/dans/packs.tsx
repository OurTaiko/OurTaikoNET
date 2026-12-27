// The packs 段位 courses are shown in: each a card at the top of the dojo, and a page of its own
// with the whole set in its order.
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { SealCheckIcon, SlidersHorizontalIcon } from '@phosphor-icons/react'
import { isMissing } from '../api/missing'
import type { DanPack } from '../api/types'
import { EmptyState } from '../components/empty-state'
import { PageHero } from '../components/page-hero'
import { ReadProblem } from '../components/page-problem'
import { Badge } from '../components/ui/badge'
import { buttonVariants } from '../components/ui/button'
import { Skeleton } from '../components/ui/skeleton'
import { danTitle, localText } from '../dan-title'
import { usePageMeta } from '../head'
import { formatLocale } from '../i18n'
import { Notice } from '../notifications'
import { danQueries } from '../queries/dans'
import { danPackAddress } from '../search/catalogs'
import { useSession, type Account } from '../session'
import { DanCard, DanPlaque, FormalBadge } from './parts'
import { packRoles, givesBadges } from './rules'

/** Where packs are made and changed. */
export const packManager = '/manage/dan-packs'

/** The day a pack came out, in the page's words; it is a day, of no time zone. */
export function PackDate({ day }: { day: string }) {
  const { i18n } = useTranslation()
  return (
    <time dateTime={day}>
      {new Date(`${day}T00:00:00`).toLocaleDateString(formatLocale(i18n.language), {
        dateStyle: 'long',
      })}
    </time>
  )
}

/** What a formal pack is, said beside it: passing its courses gives badges. */
function GivesBadges() {
  const { t } = useTranslation()
  return (
    <span className="inline-flex items-center gap-1.5 text-sm font-semibold text-primary">
      <SealCheckIcon className="size-4 shrink-0" aria-hidden="true" />
      {t('dans.packs.givesBadges')}
    </span>
  )
}

function PackCard({ pack }: { pack: DanPack }) {
  const { t, i18n } = useTranslation()
  const about = localText(pack.description, i18n.resolvedLanguage)
  return (
    // The whole card opens the pack: the heading's link is stretched over it.
    <article className="relative flex flex-col gap-3 rounded-[20px] bg-card p-5 shadow-elev-1 transition-[translate,box-shadow] duration-200 ease-emphasized hover:-translate-y-0.5 hover:shadow-elev-2 has-[h3_a:focus-visible]:ring-3 has-[h3_a:focus-visible]:ring-ring has-[h3_a:focus-visible]:ring-offset-2 motion-reduce:transform-none motion-reduce:transition-none">
      <header className="space-y-1">
        <div className="flex items-start gap-2">
          <h3 className="min-w-0 flex-1 text-xl leading-snug font-extrabold tracking-tight wrap-anywhere">
            <Link
              to={danPackAddress(pack.id)}
              className="outline-none after:absolute after:inset-0 after:rounded-[20px]"
            >
              {danTitle(pack.title, i18n.resolvedLanguage)}
            </Link>
          </h3>
          {pack.formal && <FormalBadge gives={givesBadges(pack)} />}
        </div>
        <p className="text-xs text-muted-foreground">
          {t('dans.count', { count: pack.dans.length })} · <PackDate day={pack.releasedOn} />
        </p>
      </header>
      {about && <p className="line-clamp-2 text-sm text-muted-foreground">{about}</p>}
      {/* Its courses as they hang in the dojo, in order; the pack's page names them. */}
      <div className="flex flex-wrap gap-1" aria-hidden="true">
        {pack.dans.map((dan) => (
          <DanPlaque key={dan.id} dan={dan} size="xs" />
        ))}
      </div>
      {givesBadges(pack) && (
        <p className="mt-auto pt-1">
          <GivesBadges />
        </p>
      )}
    </article>
  )
}

/** The published packs, at the top of the dojo; nothing while there are none. */
export function Packs() {
  const { t } = useTranslation()
  const session = useSession<Account>()
  const read = useQuery(danQueries.packs())
  const packs = read.data?.filter((pack) => pack.published)
  const { manages } = packRoles(session.user)
  if (!manages && packs?.length === 0) return null
  return (
    <section className="space-y-4" aria-labelledby="dan-packs-heading">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <h2 id="dan-packs-heading" className="text-2xl font-extrabold tracking-tight">
          {t('dans.packs.heading')}
        </h2>
        {manages && (
          <Link className={buttonVariants({ variant: 'outline', size: 'sm' })} to={packManager}>
            <SlidersHorizontalIcon aria-hidden="true" />
            {t('dans.packs.manage')}
          </Link>
        )}
      </div>
      {read.error && !packs && <Notice>{read.error.message}</Notice>}
      {packs?.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('dans.packs.none')}</p>
      )}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2 2xl:grid-cols-3">
        {read.isPending && <Skeleton className="h-44 rounded-[20px]" />}
        {packs?.map((pack) => (
          <PackCard key={pack.id} pack={pack} />
        ))}
      </div>
    </section>
  )
}

/** A pack: what it is, and its courses in its order. */
export function DanPackPage() {
  const { t, i18n } = useTranslation()
  const { id = '' } = useParams()
  const session = useSession<Account>()
  const read = useQuery(danQueries.pack(id))
  const pack = read.data
  // What was read before stays on show when reading it again fails.
  const problem = pack ? null : read.error
  const title = pack && danTitle(pack.title, i18n.resolvedLanguage)
  const about = pack && localText(pack.description, i18n.resolvedLanguage)
  usePageMeta({
    title: isMissing(problem) ? t('dans.packs.notFound') : title,
    noindex: isMissing(problem) || pack?.published === false,
    description: pack && (about || t('meta.danPack', { title, count: pack.dans.length })),
  })
  if (problem)
    return (
      <ReadProblem
        error={problem}
        missing={t('dans.packs.notFound')}
        onRetry={() => void read.refetch()}
      >
        <Link to="/dans">{t('dans.backToAll')}</Link>
      </ReadProblem>
    )
  if (!pack) return <p role="status">{t('dans.loading')}</p>
  return (
    <section className="space-y-6" aria-labelledby="dan-pack-heading">
      <PageHero
        id="dan-pack-heading"
        title={danTitle(pack.title, i18n.resolvedLanguage)}
        note={
          <span className="text-sm text-muted-foreground tabular-nums">
            {t('dans.count', { count: pack.dans.length })}
          </span>
        }
        actions={
          packRoles(session.user).manages && (
            <Link
              className={buttonVariants({ variant: 'outline', className: 'self-start' })}
              to={`${packManager}/${encodeURIComponent(pack.id)}`}
            >
              <SlidersHorizontalIcon aria-hidden="true" />
              {t('dans.packs.manage')}
            </Link>
          )
        }
      >
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2 text-sm text-muted-foreground">
          {pack.formal && <FormalBadge gives={givesBadges(pack)} />}
          {!pack.published && <Badge variant="outline">{t('dans.packs.unpublished')}</Badge>}
          <span>
            {t('dans.packs.releasedOn')} <PackDate day={pack.releasedOn} />
          </span>
          <Link to="/dans" className="text-link hover:underline">
            {t('dans.backToAll')}
          </Link>
        </div>
        {about && (
          <p className="max-w-[70ch] wrap-anywhere whitespace-pre-wrap text-muted-foreground">
            {about}
          </p>
        )}
        {givesBadges(pack) && (
          <p className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <GivesBadges />
            <span className="text-sm text-muted-foreground">{t('dans.packs.badgesExplained')}</span>
          </p>
        )}
        {pack.formal && !pack.published && (
          <p className="text-sm text-muted-foreground">{t('dans.packs.lockedDraft')}</p>
        )}
      </PageHero>
      {pack.dans.length === 0 && <EmptyState title={t('dans.empty')} />}
      <ol className="grid grid-cols-1 gap-4 md:grid-cols-2 2xl:grid-cols-3">
        {pack.dans.map((dan) => (
          <li key={dan.id} className="flex [&>article]:min-w-0 [&>article]:flex-1">
            <DanCard dan={dan} />
          </li>
        ))}
      </ol>
    </section>
  )
}
