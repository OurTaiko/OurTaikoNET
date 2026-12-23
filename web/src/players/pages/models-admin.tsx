import { useState } from 'react'
import { Link, Navigate, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  ArrowUUpLeftIcon,
  CubeFocusIcon,
  PencilSimpleIcon,
  SealCheckIcon,
  TrashIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type { QueuedModelReview } from '@players/api/types'
import { ModelPreview, ModelRow, Pages, WordsDialog } from '@players/components/model-parts'
import { NoteField } from '@players/components/title-form'
import { Notice } from '@players/notice'
import { playerQueries } from '@players/queries'
import { useSession } from '@players/session'
import { useRun } from '@players/use-run'
import { RelativeTime } from '@sitekit/comments'
import { SearchInput } from '@sitekit/components/search-input'
import { Badge } from '@sitekit/components/ui/badge'
import { Button } from '@sitekit/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@sitekit/components/ui/card'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@sitekit/components/ui/tabs'
import { cn } from '@sitekit/lib/utils'
import { useNotification } from '@sitekit/notification-context'
import { forgetPlayerModels, type PlayerModel } from '@sitekit/player-model'

const tabs = ['reviews', 'all'] as const

function Asked({ review }: { review: QueuedModelReview }) {
  const { t } = useTranslation()
  return (
    <div className="space-y-1 rounded-xl border bg-card px-3 py-2 text-sm">
      <p className="text-xs font-semibold text-muted-foreground">{t('reviews.request')}</p>
      <p className="whitespace-pre-line">{review.request}</p>
      {review.reply && (
        <p className="whitespace-pre-line">
          {t('titles.review.replied')}
          {review.reply}
        </p>
      )}
    </div>
  )
}

/** One request to make a model public, and the form that decides it. */
function PendingModel({ review, onPreview }: { review: QueuedModelReview; onPreview: () => void }) {
  const { t } = useTranslation()
  const { csrfToken } = useSession()
  const { busy, run } = useRun()
  const [reply, setReply] = useState('')
  const decide = (approve: boolean) =>
    void run(() =>
      api(
        endpoints.adminPlayerModelReview(review.id),
        jsonRequest('POST', { approve, reply }, csrfToken),
      ),
    )
  return (
    <ModelRow
      model={review.model}
      pending
      actions={
        <Button size="sm" variant="outline" onClick={onPreview}>
          <CubeFocusIcon aria-hidden="true" />
          {t('models.preview')}
        </Button>
      }
    >
      <Asked review={review} />
      <NoteField
        id={`model-reply-${review.id}`}
        label={t('reviews.reply')}
        hint={t('reviews.replyHint')}
        value={reply}
        onChange={setReply}
        disabled={busy}
      />
      <div className="flex flex-wrap gap-2">
        <Button disabled={busy} onClick={() => decide(true)}>
          <SealCheckIcon aria-hidden="true" />
          {t('reviews.approve')}
        </Button>
        <Button variant="outline" disabled={busy} onClick={() => decide(false)}>
          <ArrowUUpLeftIcon aria-hidden="true" />
          {t('reviews.return')}
        </Button>
      </div>
    </ModelRow>
  )
}

/**
 * /manage/models, for the title managers, who look after the players' models too: the requests to
 * make one public, and every model there is. The way here is on the catalog (/models).
 */
export function ModelsAdminPage() {
  const { t } = useTranslation()
  const { user, loading } = useSession()
  const [params, setParams] = useSearchParams()
  const tab = tabs.find((name) => name === params.get('tab')) ?? 'reviews'
  const waiting = useQuery({
    ...playerQueries.modelReviews('pending', 1),
    enabled: !!user?.isAdmin,
  })
  if (loading) return null
  if (!user?.isAdmin) return <Navigate to="/models" replace />
  const count = waiting.data?.total ?? 0
  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h1 className="text-2xl font-extrabold tracking-tight sm:text-3xl">{t('models.manage')}</h1>
        <Link to="/models" className="text-sm text-link hover:underline">
          {t('models.catalogLink')}
        </Link>
      </div>
      <Tabs
        value={tab}
        onValueChange={(value) =>
          setParams(value === 'reviews' ? {} : { tab: String(value) }, { replace: true })
        }
        className="gap-5"
      >
        <div className="-m-1 max-w-full overflow-x-auto p-1">
          <TabsList aria-label={t('models.manage')}>
            <TabsTrigger value="reviews">
              {t('admin.tabs.reviews')}
              {count > 0 && (
                <span
                  className="rounded-full bg-primary px-1.5 text-[11px] leading-5 font-semibold text-primary-foreground tabular-nums"
                  data-testid="review-count"
                >
                  {count}
                </span>
              )}
            </TabsTrigger>
            <TabsTrigger value="all">{t('models.all')}</TabsTrigger>
          </TabsList>
        </div>
        <TabsContent value="reviews">
          <ModelReviews />
        </TabsContent>
        <TabsContent value="all">
          <AllModels />
        </TabsContent>
      </Tabs>
    </div>
  )
}

/** The requests that wait for a decision, and those decided. */
function ModelReviews() {
  const { t } = useTranslation()
  const [shown, setShown] = useState<PlayerModel | null>(null)
  const [at, setAt] = useState(1)
  const waiting = useQuery(playerQueries.modelReviews('pending', 1))
  const decided = useQuery(playerQueries.modelReviews('decided', at))
  const failure = [waiting, decided].find((read) => read.error && !read.data)?.error
  return (
    <div className="space-y-6">
      {failure && <Notice>{failure.message}</Notice>}
      <Card className="rounded-3xl">
        <CardHeader>
          <CardTitle>{t('reviews.waiting')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <p className="text-sm text-muted-foreground">{t('models.reviewHint')}</p>
          {!waiting.data ? (
            !waiting.error && <Skeleton className="h-40 w-full rounded-2xl" />
          ) : waiting.data.items.length === 0 ? (
            <p className="py-8 text-center text-muted-foreground">{t('reviews.none')}</p>
          ) : (
            <ul className="divide-y rounded-2xl border" data-testid="pending-models">
              {waiting.data.items.map((review) => (
                <PendingModel
                  key={review.id}
                  review={review}
                  onPreview={() => setShown(review.model)}
                />
              ))}
            </ul>
          )}
        </CardContent>
      </Card>

      <Card className="rounded-3xl">
        <CardHeader>
          <CardTitle>{t('reviews.decided')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          {!decided.data ? (
            !decided.error && <Skeleton className="h-24 w-full rounded-2xl" />
          ) : decided.data.items.length === 0 ? (
            <p className="py-6 text-center text-muted-foreground">{t('reviews.noneDecided')}</p>
          ) : (
            <ul className="divide-y" data-testid="decided-models">
              {decided.data.items.map((review) => (
                <li key={review.id} className="space-y-2 py-3 text-sm">
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <b>{review.model.name}</b>
                    <Badge variant={review.status === 'approved' ? 'default' : 'outline'}>
                      {t(`reviews.status.${review.status}`)}
                    </Badge>
                    <span className="text-muted-foreground">
                      <RelativeTime value={review.decidedAt ?? review.createdAt} />
                      {review.reviewerName &&
                        ` · ${t('reviews.by', { name: review.reviewerName })}`}
                    </span>
                  </div>
                  <Asked review={review} />
                </li>
              ))}
            </ul>
          )}
          <Pages page={at} of={decided.data} onChange={setAt} />
        </CardContent>
      </Card>
      {shown && <ModelPreview model={shown} onDismiss={() => setShown(null)} />}
    </div>
  )
}

/**
 * Every model there is. A private one is seen in its creator's plays, so it can be removed here,
 * but is its creator's to describe.
 */
function AllModels() {
  const { t } = useTranslation()
  const { csrfToken } = useSession()
  const { busy, run } = useRun()
  const { confirm } = useNotification()
  const [shown, setShown] = useState<PlayerModel | null>(null)
  const [editing, setEditing] = useState<PlayerModel | null>(null)
  const [query, setQuery] = useState('')
  const [typing, setTyping] = useState(false)
  const [at, setAt] = useState(1)
  const all = useQuery(playerQueries.adminModels(at, query))
  const remove = async (model: PlayerModel) => {
    const yes = await confirm({
      message: t('models.confirmRemove', { name: model.name, count: model.users }),
      confirmLabel: t('admin.delete'),
      destructive: true,
    })
    if (!yes) return
    const failed = await run(() =>
      api(endpoints.adminPlayerModel(model.hash), jsonRequest('DELETE', {}, csrfToken)),
    )
    if (!failed) await forgetPlayerModels()
  }
  return (
    <Card className="rounded-3xl">
      <CardHeader className="flex flex-row flex-wrap items-center gap-3">
        <CardTitle className="mr-auto">
          {t('models.all')}
          {all.data && (
            <span className="ml-2 text-sm font-normal text-muted-foreground">{all.data.total}</span>
          )}
        </CardTitle>
        <div className="flex w-64 min-w-0">
          <SearchInput
            value={query}
            onSearch={(text) => {
              setQuery(text)
              setAt(1)
            }}
            onPendingChange={setTyping}
            label={t('models.search')}
            placeholder={t('models.searchPlaceholder')}
          />
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {all.error && !all.data && <Notice>{all.error.message}</Notice>}
        {!all.data ? (
          !all.error && <Skeleton className="h-24 w-full rounded-2xl" />
        ) : all.data.items.length === 0 ? (
          <p className="py-6 text-center text-muted-foreground">
            {query ? t('models.noMatch') : t('models.noneAtAll')}
          </p>
        ) : (
          <ul
            className={cn('divide-y rounded-2xl border', typing && 'opacity-60')}
            data-testid="all-models"
          >
            {all.data.items.map((model) => (
              <ModelRow
                key={model.hash}
                model={model}
                actions={
                  <>
                    <Button size="sm" variant="outline" onClick={() => setShown(model)}>
                      <CubeFocusIcon aria-hidden="true" />
                      {t('models.preview')}
                    </Button>
                    {model.visibility === 'public' && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={busy}
                        onClick={() => setEditing(model)}
                      >
                        <PencilSimpleIcon aria-hidden="true" />
                        {t('titles.edit')}
                      </Button>
                    )}
                    <Button
                      size="sm"
                      variant="destructive"
                      disabled={busy}
                      onClick={() => void remove(model)}
                    >
                      <TrashIcon aria-hidden="true" />
                      {t('admin.delete')}
                    </Button>
                  </>
                }
              />
            ))}
          </ul>
        )}
        <Pages page={at} of={all.data} onChange={setAt} />
      </CardContent>
      {shown && <ModelPreview model={shown} onDismiss={() => setShown(null)} />}
      {editing && (
        <WordsDialog
          model={editing}
          busy={busy}
          onDismiss={() => setEditing(null)}
          onSave={async (words) => {
            const failed = await run(
              () =>
                api(endpoints.adminPlayerModel(editing.hash), jsonRequest('PUT', words, csrfToken)),
              undefined,
              true,
            )
            if (!failed) setEditing(null)
            return failed
          }}
        />
      )}
    </Card>
  )
}
