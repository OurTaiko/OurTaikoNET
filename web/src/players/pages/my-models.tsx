import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import {
  ArrowsClockwiseIcon,
  ArrowUUpLeftIcon,
  ClockCounterClockwiseIcon,
  CubeFocusIcon,
  PaperPlaneTiltIcon,
  PencilSimpleIcon,
  PersonIcon,
  TrashIcon,
  UploadSimpleIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type { ModelReview, OwnModel } from '@players/api/types'
import {
  Cancel,
  ModelCard,
  ModelFields,
  ModelFileFields,
  modelGrid,
  modelNameLimit,
  ModelPreview,
  UseModel,
  versionInUse,
  WordsDialog,
  type ModelWords,
} from '@players/components/model-parts'
import { ModelVersions, UpdateDialog } from '@players/components/model-versions'
import { NoteField, VisibilityMark } from '@players/components/title-form'
import { Notice } from '@players/notice'
import { useSession } from '@players/session'
import { useMyModels } from '@players/use-models'
import { myModelsPage } from './models'
import { EmptyState } from '@sitekit/components/empty-state'
import { Button, buttonVariants } from '@sitekit/components/ui/button'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { cn } from '@sitekit/lib/utils'
import { Modal } from '@sitekit/notifications'
import { useNotification } from '@sitekit/notification-context'
import type { PlayerModel } from '@sitekit/player-model'

type Doing =
  | { what: 'preview'; model: PlayerModel | null }
  | { what: 'upload' }
  | { what: 'versions'; model: PlayerModel }
  | { what: 'update'; model: OwnModel }
  | { what: 'change'; model: OwnModel }
  | { what: 'publish'; model: OwnModel }

function ReviewNote({ review }: { review: ModelReview }) {
  const { t } = useTranslation()
  return (
    <div
      className={cn(
        'space-y-1 rounded-xl border px-3 py-2 text-sm',
        review.status === 'returned' && 'border-destructive/30 bg-destructive/5',
      )}
    >
      <p className="text-xs font-semibold">
        {t(
          review.kind === 'update'
            ? `models.review.${review.status}`
            : `titles.review.publish.${review.status}`,
        )}
      </p>
      <p className="whitespace-pre-line text-muted-foreground">
        {t('titles.review.asked')}
        {review.request}
      </p>
      {review.reply && (
        <p className="whitespace-pre-line">
          {t('titles.review.replied')}
          {review.reply}
        </p>
      )}
    </div>
  )
}

/**
 * /me/models: the models the signed-in player uploaded, and who strikes in their plays. A model
 * they upload is private, theirs alone to choose and one of a few places, until a review makes it
 * public. They give a private one another file as they like; for a public one that takes a review
 * too, unless they decide those themselves. The models anyone may choose are in the catalog (/models).
 */
export function MyModelsPage() {
  const { t } = useTranslation()
  const session = useSession()
  const { csrfToken } = session
  const { mine, error, busy, change: run, choose } = useMyModels()
  const { confirm } = useNotification()
  const [doing, setDoing] = useState<Doing | null>(null)
  // A request for review was just sent: where its answer will come is said once.
  const [sent, setSent] = useState(false)
  if (session.loading) return <p role="status">{t('messages.loadingAccount')}</p>
  if (!session.user)
    return (
      <EmptyState title={t('models.signIn')}>
        <a
          className={buttonVariants({ variant: 'default', size: 'default' })}
          href={endpoints.login(myModelsPage)}
        >
          {t('messages.signIn')}
        </a>
      </EmptyState>
    )
  const chosen = mine?.chosen ?? null
  const full = !!mine && mine.used >= mine.limit
  const change: typeof run = (work, quiet) => {
    setSent(false)
    return run(work, quiet)
  }
  const remove = async (model: PlayerModel) => {
    const yes = await confirm({
      message: t('models.confirmDelete', { name: model.name }),
      confirmLabel: t('titles.delete'),
      destructive: true,
    })
    if (yes)
      void change(() =>
        api(endpoints.myPlayerModel(model.hash), jsonRequest('DELETE', {}, csrfToken)),
      )
  }
  const withdraw = (review: ModelReview) =>
    void change(() =>
      api(endpoints.myPlayerModelReview(review.id), jsonRequest('DELETE', {}, csrfToken)),
    )
  const { isAdmin } = session.user
  const updatesAtOnce = (model: PlayerModel) => isAdmin || model.visibility === 'private'
  const close = () => setDoing(null)
  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h1 className="text-2xl font-extrabold tracking-tight sm:text-3xl">{t('models.mine')}</h1>
        <Link to="/models" className="text-sm text-link hover:underline">
          {t('models.catalogLink')}
        </Link>
      </div>
      {error && <Notice>{error}</Notice>}

      {mine && (
        <div className="flex flex-wrap items-center gap-3 rounded-[20px] bg-card px-4 py-3 text-sm shadow-elev-1">
          <PersonIcon aria-hidden="true" className="size-5 shrink-0 text-primary" />
          <p className="min-w-0 flex-1 basis-56" data-testid="chosen-model">
            {t('models.using')}
            <b>{chosen?.name ?? t('models.builtIn')}</b>
            {chosen && chosen.latestVersion > 1 && (
              <> · {t('models.version', { number: chosen.version })}</>
            )}
          </p>
          {chosen && chosen.version < chosen.latestVersion && (
            <Button size="sm" onClick={() => setDoing({ what: 'versions', model: chosen })}>
              <ClockCounterClockwiseIcon aria-hidden="true" />
              {t('models.newer', { number: chosen.latestVersion })}
            </Button>
          )}
          <Button
            size="sm"
            variant="outline"
            onClick={() => setDoing({ what: 'preview', model: chosen })}
          >
            <CubeFocusIcon aria-hidden="true" />
            {t('models.preview')}
          </Button>
          {chosen && (
            <Button size="sm" variant="outline" disabled={busy} onClick={() => choose(null)}>
              {t('models.useBuiltIn')}
            </Button>
          )}
        </div>
      )}

      <section className="space-y-4" aria-labelledby="uploaded-heading">
        <div className="flex flex-wrap items-center gap-3">
          <h2 id="uploaded-heading" className="mr-auto text-lg font-bold">
            {t('models.uploaded')}
          </h2>
          {mine && (
            <span className="text-sm text-muted-foreground" data-testid="model-quota">
              {t('models.quota', { used: mine.used, limit: mine.limit })}
            </span>
          )}
          <Button
            size="sm"
            disabled={!mine || full || busy}
            onClick={() => setDoing({ what: 'upload' })}
          >
            <UploadSimpleIcon aria-hidden="true" />
            {t('models.upload')}
          </Button>
        </div>
        <p className="text-sm text-muted-foreground">
          {full ? t('models.limitReached', { limit: mine.limit }) : t('models.mineHint')}
        </p>
        {sent && <Notice kind="info">{t('titles.review.sent')}</Notice>}
        {!mine ? (
          !error && <Skeleton className="h-44 w-full rounded-[20px]" />
        ) : mine.models.length === 0 ? (
          <EmptyState title={t('models.noneMine')} />
        ) : (
          <ul className={modelGrid} data-testid="my-models">
            {mine.models.map((model) => {
              const { review } = model
              const waiting = review?.status === 'pending' ? review : null
              const own = model.visibility === 'private'
              return (
                <ModelCard
                  key={model.id}
                  model={model}
                  inUse={chosen?.id === model.id}
                  usedVersion={versionInUse(model, chosen)}
                  mark={<VisibilityMark title={model} pending={!!waiting} />}
                  onPreview={() => setDoing({ what: 'preview', model })}
                  onVersions={() => setDoing({ what: 'versions', model })}
                  actions={
                    <>
                      <UseModel model={model} chosen={chosen} busy={busy} choose={choose} />
                      {!waiting && (
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={busy}
                          onClick={() => setDoing({ what: 'update', model })}
                        >
                          <ArrowsClockwiseIcon aria-hidden="true" />
                          {t(updatesAtOnce(model) ? 'models.update' : 'models.askUpdate')}
                        </Button>
                      )}
                      {waiting && (
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={busy}
                          onClick={() => withdraw(waiting)}
                        >
                          <ArrowUUpLeftIcon aria-hidden="true" />
                          {t('titles.review.withdraw')}
                        </Button>
                      )}
                      {own && !waiting && (
                        <>
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={busy}
                            onClick={() => setDoing({ what: 'publish', model })}
                          >
                            <PaperPlaneTiltIcon aria-hidden="true" />
                            {t('titles.review.ask')}
                          </Button>
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={busy}
                            onClick={() => setDoing({ what: 'change', model })}
                          >
                            <PencilSimpleIcon aria-hidden="true" />
                            {t('titles.edit')}
                          </Button>
                        </>
                      )}
                      {own && (
                        <Button
                          size="sm"
                          variant="destructive"
                          disabled={busy}
                          onClick={() => void remove(model)}
                        >
                          <TrashIcon aria-hidden="true" />
                          {t('titles.delete')}
                        </Button>
                      )}
                    </>
                  }
                >
                  {review && review.status !== 'withdrawn' && <ReviewNote review={review} />}
                </ModelCard>
              )
            })}
          </ul>
        )}
      </section>

      {doing?.what === 'preview' && <ModelPreview model={doing.model} onDismiss={close} />}
      {doing?.what === 'upload' && (
        <UploadDialog
          busy={busy}
          onDismiss={close}
          onSend={async (form) => {
            const failure = await change(
              () =>
                api(endpoints.myPlayerModels, {
                  method: 'POST',
                  headers: { 'X-CSRF-Token': csrfToken },
                  body: form,
                }),
              true,
            )
            if (!failure) close()
            return failure
          }}
        />
      )}
      {doing?.what === 'versions' && <ModelVersions model={doing.model} onDismiss={close} />}
      {doing?.what === 'update' && (
        <UpdateDialog
          model={doing.model}
          direct={updatesAtOnce(doing.model)}
          busy={busy}
          onDismiss={close}
          onSend={async (form) => {
            const { model } = doing
            const address =
              model.visibility === 'public' && isAdmin
                ? endpoints.adminPlayerModelVersions(model.hash)
                : endpoints.myPlayerModelVersions(model.hash)
            const failure = await change(
              () =>
                api(address, {
                  method: 'POST',
                  headers: { 'X-CSRF-Token': csrfToken },
                  body: form,
                }),
              true,
            )
            if (!failure) {
              close()
              if (!updatesAtOnce(model)) setSent(true)
            }
            return failure
          }}
        />
      )}
      {doing?.what === 'change' && (
        <WordsDialog
          model={doing.model}
          busy={busy}
          onDismiss={close}
          onSave={async (words) => {
            const failure = await change(
              () =>
                api(
                  endpoints.myPlayerModel(doing.model.hash),
                  jsonRequest('PUT', words, csrfToken),
                ),
              true,
            )
            if (!failure) close()
            return failure
          }}
        />
      )}
      {doing?.what === 'publish' && (
        <PublishDialog
          model={doing.model}
          busy={busy}
          onDismiss={close}
          onAsk={async (request) => {
            const failure = await change(
              () =>
                api(
                  endpoints.myPlayerModelReviews(doing.model.hash),
                  jsonRequest('POST', { request }, csrfToken),
                ),
              true,
            )
            if (!failure) {
              close()
              setSent(true)
            }
            return failure
          }}
        />
      )}
    </div>
  )
}

/** Adds a model from a file, which is shown striking before it is sent. The server checks it. */
function UploadDialog({
  busy,
  onDismiss,
  onSend,
}: {
  busy: boolean
  onDismiss: () => void
  /** Sends the form; answers what went wrong, or nothing. */
  onSend: (form: FormData) => Promise<string>
}) {
  const { t } = useTranslation()
  const [file, setFile] = useState<File | null>(null)
  const [words, setWords] = useState<ModelWords>({ name: '', description: '' })
  const [mayShare, setMayShare] = useState(false)
  const [error, setError] = useState('')
  const pick = (picked: File | null) => {
    setError('')
    setFile(picked)
    if (picked && !words.name)
      setWords({ ...words, name: picked.name.replace(/\.glb$/i, '').slice(0, modelNameLimit) })
  }
  const send = () => {
    if (!file) return
    const form = new FormData()
    form.set('model', file)
    form.set('name', words.name)
    form.set('description', words.description)
    void onSend(form).then(setError)
  }
  return (
    <Modal
      title={t('models.upload')}
      busy={busy}
      onDismiss={onDismiss}
      className="sm:max-w-2xl"
      actions={
        <>
          <Cancel busy={busy} />
          <Button disabled={busy || !file || !words.name.trim() || !mayShare} onClick={send}>
            {busy ? t('models.sending') : t('models.send')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <ModelFileFields
          file={file}
          onPick={pick}
          mayShare={mayShare}
          onMayShare={setMayShare}
          disabled={busy}
        >
          <ModelFields words={words} onChange={setWords} disabled={busy} />
        </ModelFileFields>
        {/* By the button, which is where one looks after sending. */}
        {error && <Notice>{error}</Notice>}
      </div>
    </Modal>
  )
}

/** Asks the title managers to make a private model public as it is. */
function PublishDialog({
  model,
  busy,
  onDismiss,
  onAsk,
}: {
  model: PlayerModel
  busy: boolean
  onDismiss: () => void
  onAsk: (request: string) => Promise<string>
}) {
  const { t } = useTranslation()
  const [request, setRequest] = useState('')
  const [error, setError] = useState('')
  return (
    <Modal
      title={t('models.publish', { name: model.name })}
      busy={busy}
      onDismiss={onDismiss}
      actions={
        <>
          <Cancel busy={busy} />
          <Button
            disabled={busy || !request.trim()}
            onClick={() => void onAsk(request).then(setError)}
          >
            {t('titles.review.send')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-muted-foreground">{t('models.publishHint')}</p>
        {error && <Notice>{error}</Notice>}
        <NoteField
          id="model-request"
          label={t('models.request')}
          hint={t('models.requestHint')}
          value={request}
          onChange={setRequest}
          disabled={busy}
          required
        />
      </div>
    </Modal>
  )
}
