import { useCallback, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { PersonIcon, ShieldStarIcon } from '@phosphor-icons/react'
import { endpoints } from '@players/api/endpoints'
import {
  ModelCard,
  modelGrid,
  ModelPreview,
  Pages,
  UseButton,
  UseModel,
  versionInUse,
} from '@players/components/model-parts'
import { ModelVersions } from '@players/components/model-versions'
import { Notice } from '@players/notice'
import { playerQueries } from '@players/queries'
import { useSession } from '@players/session'
import { useMyModels } from '@players/use-models'
import { EmptyState } from '@sitekit/components/empty-state'
import { PageHero } from '@sitekit/components/page-hero'
import { SearchInput } from '@sitekit/components/search-input'
import { buttonVariants } from '@sitekit/components/ui/button'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { cn } from '@sitekit/lib/utils'
import type { PlayerModel } from '@sitekit/player-model'

/** The page of the signed-in player's own models. */
export const myModelsPage = '/me/models'

/** The way to the review of models, for those who decide it, with how many wait. */
function ManageLink() {
  const { t } = useTranslation()
  const waiting = useQuery(playerQueries.modelReviews('pending', 1)).data?.total ?? 0
  return (
    <Link to="/manage/models" className={buttonVariants({ variant: 'outline', size: 'default' })}>
      <ShieldStarIcon aria-hidden="true" />
      {t('models.manage')}
      {waiting > 0 && (
        <span
          className="rounded-full bg-primary px-1.5 text-[11px] leading-5 font-semibold text-primary-foreground tabular-nums"
          data-testid="review-count"
        >
          {waiting}
        </span>
      )}
    </Link>
  )
}

/**
 * The catalog: who may strike the drum in the virtual hands of a player's recorded plays. The
 * person who comes with the player is first, then every public model, the most used first. A model
 * a player uploaded is private and not here until a review makes it public; the player's own are
 * on their page of models.
 */
export function ModelsPage() {
  const { t } = useTranslation()
  const { user } = useSession()
  const { mine, busy, choose } = useMyModels()
  // What is searched is in the address, as in the catalog of titles.
  const [params, setParams] = useSearchParams()
  const query = params.get('q') ?? ''
  const [at, setAt] = useState(1)
  const setQuery = useCallback(
    (text: string) => {
      setAt(1)
      setParams(
        (current) => {
          const next = new URLSearchParams(current)
          if (text.trim()) next.set('q', text.trim())
          else next.delete('q')
          return next
        },
        { replace: true },
      )
    },
    [setParams],
  )
  // What is typed is searched for a moment later; the list waits dimmed meanwhile.
  const [typing, setTyping] = useState(false)
  const [shown, setShown] = useState<{ model: PlayerModel | null } | null>(null)
  const [versionsOf, setVersionsOf] = useState<PlayerModel | null>(null)
  const { data: list, error } = useQuery(playerQueries.models(at, query))
  const chosen = mine?.chosen ?? null
  const withBuiltIn = !query && at === 1
  return (
    <section className="space-y-4" aria-labelledby="models-heading">
      <PageHero
        id="models-heading"
        title={t('models.heading')}
        note={
          list &&
          !query && (
            <p className="text-sm text-muted-foreground" role="status" aria-live="polite">
              {t('models.total', { total: list.total })}
            </p>
          )
        }
        actions={
          <div className="flex min-w-0 flex-wrap gap-2 lg:w-[30rem] lg:shrink-0">
            <div
              role="search"
              aria-label={t('models.search')}
              className="flex min-w-0 basis-full sm:basis-0 sm:grow"
            >
              <SearchInput
                value={query}
                onSearch={setQuery}
                onPendingChange={setTyping}
                label={t('models.search')}
                placeholder={t('models.searchPlaceholder')}
              />
            </div>
            {user?.isAdmin && <ManageLink />}
          </div>
        }
      >
        <p className="max-w-3xl text-muted-foreground">{t('models.about')}</p>
      </PageHero>
      <div className="flex flex-wrap items-center gap-3 rounded-[20px] bg-card px-4 py-3 text-sm shadow-elev-1">
        <PersonIcon aria-hidden="true" className="size-5 shrink-0 text-primary" />
        <p className="min-w-0 flex-1 basis-56 text-muted-foreground">
          {user ? t('models.makeYourOwn') : t('models.signIn')}
        </p>
        {user ? (
          <Link to={myModelsPage} className={buttonVariants({ variant: 'outline', size: 'sm' })}>
            {t('models.mine')}
          </Link>
        ) : (
          <a
            href={endpoints.login('/models')}
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('messages.signIn')}
          </a>
        )}
      </div>
      {error && !list && <Notice>{error.message}</Notice>}
      {!list ? (
        !error && (
          <div className={modelGrid} aria-busy="true">
            {Array.from({ length: 6 }, (_, n) => (
              <Skeleton key={n} className="h-56 rounded-[20px]" />
            ))}
          </div>
        )
      ) : list.items.length === 0 && !withBuiltIn ? (
        <EmptyState title={t('models.noMatch')} />
      ) : (
        <ul className={cn(modelGrid, typing && 'opacity-60')} data-testid="model-catalog">
          {withBuiltIn && (
            <ModelCard
              model={null}
              inUse={!!mine && !chosen}
              onPreview={() => setShown({ model: null })}
              actions={chosen && <UseButton inUse={false} busy={busy} onUse={() => choose(null)} />}
            />
          )}
          {list.items.map((model) => {
            return (
              <ModelCard
                key={model.id}
                model={model}
                inUse={chosen?.id === model.id}
                usedVersion={versionInUse(model, chosen)}
                onPreview={() => setShown({ model })}
                onVersions={() => setVersionsOf(model)}
                actions={
                  mine && <UseModel model={model} chosen={chosen} busy={busy} choose={choose} />
                }
              />
            )
          })}
        </ul>
      )}
      <Pages page={at} of={list} onChange={setAt} />
      {versionsOf && <ModelVersions model={versionsOf} onDismiss={() => setVersionsOf(null)} />}
      {shown && <ModelPreview model={shown.model} onDismiss={() => setShown(null)} />}
    </section>
  )
}
