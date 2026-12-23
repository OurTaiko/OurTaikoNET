import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  ArrowUUpLeftIcon,
  CubeFocusIcon,
  PaperPlaneTiltIcon,
  PencilSimpleIcon,
  TrashIcon,
  UploadSimpleIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type { ModelReview, OwnModel } from '@players/api/types'
import {
  ModelFields,
  modelNameLimit,
  ModelPreview,
  ModelRow,
  Pages,
  type ModelWords,
} from '@players/components/model-parts'
import { ModelStage } from '@players/components/model-stage'
import { NoteField } from '@players/components/title-form'
import { Notice } from '@players/notice'
import { playerQueries } from '@players/queries'
import { useSession } from '@players/session'
import { useRun } from '@players/use-run'
import { EmptyState } from '@sitekit/components/empty-state'
import { PageHero } from '@sitekit/components/page-hero'
import { SearchInput } from '@sitekit/components/search-input'
import { Button, buttonVariants } from '@sitekit/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@sitekit/components/ui/card'
import { Checkbox } from '@sitekit/components/ui/checkbox'
import { DialogClose } from '@sitekit/components/ui/dialog'
import { Input } from '@sitekit/components/ui/input'
import { Label } from '@sitekit/components/ui/label'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { cn } from '@sitekit/lib/utils'
import { Modal } from '@sitekit/notifications'
import { useNotification } from '@sitekit/notification-context'
import { forgetPlayerModels, type PlayerModel } from '@sitekit/player-model'

const page = '/player-models'
const maxBytes = 8 * 1024 * 1024
/** How a model has to be built, in the chart player's repository. */
const guide = 'https://github.com/OurTaiko/OTView/blob/main/hands/README.md'

type Doing =
  | { what: 'preview'; model: PlayerModel | null }
  | { what: 'upload' }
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
      <p className="text-xs font-semibold">{t(`titles.review.publish.${review.status}`)}</p>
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
 * /player-models: who strikes the drum in the virtual hands of a player's recorded plays. Anyone
 * sees the public models; who is signed in chooses one, or uploads their own, which are private
 * and few until a review makes one public.
 *
 * Being tried out: no menu leads here yet, only the address.
 */
export function PlayerModelsPage() {
  const { t } = useTranslation()
  const { user, csrfToken } = useSession()
  const { busy, run } = useRun()
  const { confirm } = useNotification()
  const [doing, setDoing] = useState<Doing | null>(null)
  const [sent, setSent] = useState(false)
  const [query, setQuery] = useState('')
  const [typing, setTyping] = useState(false)
  const [at, setAt] = useState(1)
  const mineRead = useQuery({ ...playerQueries.myModels(), enabled: !!user })
  const listRead = useQuery(playerQueries.models(at, query))
  const mine = user ? mineRead.data : undefined
  const list = listRead.data
  const chosen = mine?.chosen ?? null
  const full = !!mine && mine.used >= mine.limit

  /** Does something on the server; who strikes in whose plays may be another afterwards. */
  const change = async (work: () => Promise<unknown>, quiet = false) => {
    setSent(false)
    const failure = await run(work, undefined, quiet)
    if (!failure) await forgetPlayerModels()
    return failure
  }
  const choose = (hash: string | null) =>
    void change(() => api(endpoints.chosenPlayerModel, jsonRequest('PUT', { hash }, csrfToken)))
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
  const use = (model: PlayerModel): ReactNode => (
    <>
      <Button size="sm" variant="outline" onClick={() => setDoing({ what: 'preview', model })}>
        <CubeFocusIcon aria-hidden="true" />
        {t('models.preview')}
      </Button>
      {mine && (
        <Button
          size="sm"
          variant={chosen?.hash === model.hash ? 'secondary' : 'default'}
          disabled={busy}
          onClick={() => choose(chosen?.hash === model.hash ? null : model.hash)}
        >
          {chosen?.hash === model.hash ? t('models.stop') : t('models.use')}
        </Button>
      )}
    </>
  )
  const close = () => setDoing(null)
  return (
    <section className="space-y-6" aria-labelledby="models-heading">
      <PageHero id="models-heading" title={t('models.heading')}>
        <p className="max-w-3xl text-muted-foreground">{t('models.about')}</p>
      </PageHero>

      {user ? (
        <Card className="rounded-3xl">
          <CardHeader className="flex flex-row flex-wrap items-center gap-3">
            <CardTitle className="mr-auto">{t('models.mine')}</CardTitle>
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
          </CardHeader>
          <CardContent className="space-y-4">
            {mineRead.error && !mine && <Notice>{mineRead.error.message}</Notice>}
            {sent && <Notice kind="info">{t('titles.review.sent')}</Notice>}
            {mine ? (
              <>
                <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-muted/60 p-4 text-sm">
                  <p className="mr-auto" data-testid="chosen-model">
                    {t('models.using')}
                    <b>{chosen?.name ?? t('models.builtIn')}</b>
                  </p>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => setDoing({ what: 'preview', model: chosen })}
                  >
                    <CubeFocusIcon aria-hidden="true" />
                    {t('models.preview')}
                  </Button>
                  {chosen && (
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={busy}
                      onClick={() => choose(null)}
                    >
                      {t('models.useBuiltIn')}
                    </Button>
                  )}
                </div>
                <p className="text-sm text-muted-foreground">
                  {full ? t('models.limitReached', { limit: mine.limit }) : t('models.mineHint')}
                </p>
                {mine.models.length > 0 && (
                  <ul className="divide-y rounded-2xl border" data-testid="my-models">
                    {mine.models.map((model) => {
                      const { review } = model
                      const waiting = review?.status === 'pending'
                      return (
                        <ModelRow
                          key={model.hash}
                          model={model}
                          pending={waiting}
                          actions={
                            <>
                              {use(model)}
                              {waiting && (
                                <Button
                                  size="sm"
                                  variant="outline"
                                  disabled={busy}
                                  onClick={() =>
                                    void change(() =>
                                      api(
                                        endpoints.myPlayerModelReview(review.id),
                                        jsonRequest('DELETE', {}, csrfToken),
                                      ),
                                    )
                                  }
                                >
                                  <ArrowUUpLeftIcon aria-hidden="true" />
                                  {t('titles.review.withdraw')}
                                </Button>
                              )}
                              {model.visibility === 'private' && !waiting && (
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
                              {model.visibility === 'private' && (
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
                          {review && review.status !== 'withdrawn' && (
                            <ReviewNote review={review} />
                          )}
                        </ModelRow>
                      )
                    })}
                  </ul>
                )}
              </>
            ) : (
              !mineRead.error && <Skeleton className="h-24 w-full rounded-2xl" />
            )}
          </CardContent>
        </Card>
      ) : (
        <div className="flex flex-wrap items-center gap-3 rounded-[20px] bg-card px-4 py-3 text-sm shadow-elev-1">
          <p className="min-w-0 flex-1 basis-56 text-muted-foreground">{t('models.signIn')}</p>
          <a
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
            href={endpoints.login(page)}
          >
            {t('messages.signIn')}
          </a>
        </div>
      )}

      <Card className="rounded-3xl">
        <CardHeader className="flex flex-row flex-wrap items-center gap-3">
          <CardTitle className="mr-auto">
            {t('models.public')}
            {list && (
              <span className="ml-2 text-sm font-normal text-muted-foreground">{list.total}</span>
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
          {listRead.error && !list && <Notice>{listRead.error.message}</Notice>}
          {!list ? (
            !listRead.error && <Skeleton className="h-24 w-full rounded-2xl" />
          ) : list.items.length === 0 ? (
            <EmptyState title={query ? t('models.noMatch') : t('models.none')} />
          ) : (
            <ul
              className={cn('divide-y rounded-2xl border', typing && 'opacity-60')}
              data-testid="public-models"
            >
              {list.items.map((model) => (
                <ModelRow key={model.hash} model={model} actions={use(model)} />
              ))}
            </ul>
          )}
          <Pages page={at} of={list} onChange={setAt} />
        </CardContent>
      </Card>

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
    </section>
  )
}

function Cancel({ busy }: { busy: boolean }) {
  const { t } = useTranslation()
  return (
    <DialogClose render={<Button type="button" variant="outline" />} disabled={busy}>
      {t('titles.cancel')}
    </DialogClose>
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
    const large = !!picked && picked.size > maxBytes
    setError(large ? t('errors.FILE_TOO_LARGE') : '')
    setFile(large ? null : picked)
    if (picked && !large && !words.name)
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
        <div className="space-y-1 text-sm text-muted-foreground">
          <p>{t('models.rules')}</p>
          <a href={guide} target="_blank" rel="noreferrer" className="text-link hover:underline">
            {t('models.guide')}
          </a>
        </div>
        <div className="space-y-2">
          <Label htmlFor="model-file">{t('models.file')}</Label>
          <Input
            id="model-file"
            type="file"
            accept=".glb,model/gltf-binary"
            disabled={busy}
            onChange={(e) => pick(e.target.files?.[0] ?? null)}
          />
        </div>
        {file && <ModelStage person={file} />}
        <ModelFields words={words} onChange={setWords} disabled={busy} />
        <label className="flex items-start gap-2 text-sm">
          <Checkbox
            className="mt-0.5"
            checked={mayShare}
            disabled={busy}
            onCheckedChange={(checked) => setMayShare(Boolean(checked))}
          />
          {t('models.mayShare')}
        </label>
        {/* By the button, which is where one looks after sending. */}
        {error && <Notice>{error}</Notice>}
      </div>
    </Modal>
  )
}

export function WordsDialog({
  model,
  busy,
  onDismiss,
  onSave,
}: {
  model: PlayerModel
  busy: boolean
  onDismiss: () => void
  onSave: (words: ModelWords) => Promise<string>
}) {
  const { t } = useTranslation()
  const [words, setWords] = useState<ModelWords>({
    name: model.name,
    description: model.description,
  })
  const [error, setError] = useState('')
  return (
    <Modal
      title={t('models.editing')}
      busy={busy}
      onDismiss={onDismiss}
      actions={
        <>
          <Cancel busy={busy} />
          <Button
            disabled={busy || !words.name.trim()}
            onClick={() => void onSave(words).then(setError)}
          >
            {t('titles.save')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {error && <Notice>{error}</Notice>}
        <ModelFields words={words} onChange={setWords} disabled={busy} />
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
