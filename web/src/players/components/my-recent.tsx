import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CaretRightIcon } from '@phosphor-icons/react'
import { playerQueries } from '@players/queries'
import { useSession } from '@players/session'
import { RecentPlayList } from './recent-play-list'

const groups = 3

/**
 * The signed-in player's own last plays on the home page, a chart block once however often it
 * was played (as on their page), with the way to that page. Nothing for a visitor or a player
 * who has not played yet: the home page is whole without it.
 */
export function MyRecent() {
  const { t } = useTranslation()
  const { user } = useSession()
  const recent = useQuery({
    ...playerQueries.scores(user?.id ?? '', {
      view: 'all',
      sort: 'recent',
      source: 'all',
      page: 1,
    }),
    enabled: !!user,
  })
  if (!user || !recent.data?.items.length) return null
  return (
    <section
      aria-labelledby="my-recent-heading"
      data-testid="home-my-recent"
      className="min-w-0 space-y-1 rounded-[28px] bg-card px-5 py-4 shadow-elev-1"
    >
      <div className="flex flex-wrap items-center justify-between gap-x-3">
        <h2 id="my-recent-heading" className="text-xl font-extrabold tracking-tight">
          {t('home.myRecent')}
        </h2>
        <a
          href={`/players/${user.id}`}
          className="inline-flex shrink-0 items-center gap-1 rounded-md py-2 text-sm font-semibold whitespace-nowrap text-link hover:underline focus-visible:ring-3 focus-visible:ring-ring"
        >
          {t('home.myPage')}
          <CaretRightIcon aria-hidden="true" className="size-4" />
        </a>
      </div>
      <RecentPlayList rows={recent.data.items} most={groups} />
    </section>
  )
}
