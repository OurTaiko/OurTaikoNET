import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { CubeFocusIcon, DownloadSimpleIcon, LockSimpleIcon } from '@phosphor-icons/react'
import type { ModelVersion } from '@players/api/types'
import {
  Cancel,
  megabytes,
  ModelFileFields,
  ModelThumbnail,
  Pages,
  UseButton,
} from '@players/components/model-parts'
import { ModelStage } from '@players/components/model-stage'
import { NoteField } from '@players/components/title-form'
import { modelForm } from '@players/model-thumbnail'
import { Notice } from '@players/notice'
import { playerQueries } from '@players/queries'
import { useSession } from '@players/session'
import { useMyModels } from '@players/use-models'
import { playerDistributionRoots } from '@sitekit/chart-player-assets'
import { RelativeTime } from '@sitekit/comments'
import { PlayerLink } from '@sitekit/components/player-link'
import { Badge } from '@sitekit/components/ui/badge'
import { Button, buttonVariants } from '@sitekit/components/ui/button'
import { DialogClose } from '@sitekit/components/ui/dialog'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { Modal } from '@sitekit/notifications'
import { modelFile, type PlayerModel } from '@sitekit/player-model'

/**
 * Every version of a model: what is new in each, how it strikes, and, for whoever is signed in,
 * which of them to use. Its creator and the managers can fetch the files too.
 */
export function ModelVersions({ model, onDismiss }: { model: PlayerModel; onDismiss: () => void }) {
  const { t } = useTranslation()
  const { user } = useSession()
  const { mine, busy, choose } = useMyModels()
  const [at, setAt] = useState(1)
  const [shown, setShown] = useState<ModelVersion | null>(null)
  const { data, error } = useQuery(playerQueries.modelVersions(model.id, at))
  const { data: roots } = useQuery({
    queryKey: ['players', 'model-roots'],
    queryFn: playerDistributionRoots,
    staleTime: Infinity,
  })
  const { data: person } = useQuery({
    queryKey: ['players', 'model-file', shown?.hash ?? ''],
    queryFn: async () => shown && modelFile(shown, await playerDistributionRoots()),
    staleTime: Infinity,
  })
  const keeps = !!user && (user.isAdmin || user.id === model.creatorId)
  return (
    <Modal
      title={t('models.versionsOf', { name: model.name })}
      onDismiss={onDismiss}
      className="sm:max-w-3xl"
      actions={
        <DialogClose render={<Button type="button" variant="outline" />}>
          {t('models.close')}
        </DialogClose>
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-muted-foreground">{t('models.versionsHint')}</p>
        {shown && person && (
          <div className="space-y-2">
            <p className="text-sm font-semibold">{t('models.version', { number: shown.number })}</p>
            <ModelStage person={person} />
          </div>
        )}
        {error && !data && <Notice>{error.message}</Notice>}
        {!data ? (
          !error && <Skeleton className="h-40 w-full rounded-2xl" />
        ) : (
          <ul className="divide-y rounded-2xl border" data-testid="model-versions">
            {data.items.map((version) => (
              <li key={version.hash} className="space-y-2 p-4">
                <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
                  <div className="flex min-w-0 items-center gap-3">
                    <ModelThumbnail model={version} className="w-20 rounded-lg" />
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <b>{t('models.version', { number: version.number })}</b>
                        {version.number === model.latestVersion && (
                          <Badge>{t('models.newest')}</Badge>
                        )}
                        {version.visibility === 'private' && model.visibility === 'public' && (
                          <Badge variant="secondary" title={t('models.beforePublicHint')}>
                            <LockSimpleIcon aria-hidden="true" />
                            {t('models.beforePublic')}
                          </Badge>
                        )}
                      </div>
                      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
                        <RelativeTime value={version.createdAt} />
                        <PlayerLink id={version.uploaderId} className="text-link hover:underline">
                          {version.uploaderName || t('profile.unknownPlayer')}
                        </PlayerLink>
                        <span>{t('models.users', { count: version.users })}</span>
                        <span>{megabytes(version.size)}</span>
                      </div>
                    </div>
                  </div>
                  <div className="ml-auto flex flex-wrap gap-2">
                    <Button
                      size="sm"
                      variant="outline"
                      aria-pressed={shown?.hash === version.hash}
                      onClick={() => setShown(version)}
                    >
                      <CubeFocusIcon aria-hidden="true" />
                      {t('models.preview')}
                    </Button>
                    {keeps && roots && (
                      <a
                        className={buttonVariants({ variant: 'outline', size: 'sm' })}
                        href={roots[0] + version.path}
                        download
                      >
                        <DownloadSimpleIcon aria-hidden="true" />
                        {t('models.download')}
                      </a>
                    )}
                    {mine && (
                      <UseButton
                        inUse={mine.chosen?.hash === version.hash}
                        busy={busy}
                        onUse={(use) => choose(use ? version.hash : null)}
                      />
                    )}
                  </div>
                </div>
                {version.note && (
                  <p className="text-sm break-words whitespace-pre-line">{version.note}</p>
                )}
              </li>
            ))}
          </ul>
        )}
        <Pages page={at} of={data} onChange={setAt} />
      </div>
    </Modal>
  )
}

/**
 * Gives a model another file. With `direct` it is the newest version at once; without, this asks
 * the title managers, whom the note is then for.
 */
export function UpdateDialog({
  model,
  direct,
  busy,
  onDismiss,
  onSend,
}: {
  model: PlayerModel
  direct: boolean
  busy: boolean
  onDismiss: () => void
  /** Makes the form and sends it; answers what went wrong, or nothing. */
  onSend: (form: () => Promise<FormData>) => Promise<string>
}) {
  const { t } = useTranslation()
  const [file, setFile] = useState<File | null>(null)
  const [note, setNote] = useState('')
  const [mayShare, setMayShare] = useState(false)
  const [error, setError] = useState('')
  const send = () => {
    if (file) void onSend(() => modelForm(file, { note })).then(setError)
  }
  return (
    <Modal
      title={t('models.updating', { name: model.name })}
      busy={busy}
      onDismiss={onDismiss}
      className="sm:max-w-2xl"
      actions={
        <>
          <Cancel busy={busy} />
          <Button disabled={busy || !file || !mayShare || (!direct && !note.trim())} onClick={send}>
            {busy ? t('models.sending') : t(direct ? 'models.update' : 'titles.review.send')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <p className="text-sm">
          {t(direct ? 'models.updateHint' : 'models.askUpdateHint', {
            number: model.latestVersion + 1,
          })}
        </p>
        <ModelFileFields
          file={file}
          onPick={(picked) => {
            setError('')
            setFile(picked)
          }}
          mayShare={mayShare}
          onMayShare={setMayShare}
          disabled={busy}
        >
          <NoteField
            id="model-note"
            label={t('models.note')}
            hint={t(direct ? 'models.noteHint' : 'models.noteRequestHint')}
            value={note}
            onChange={setNote}
            disabled={busy}
            required={!direct}
          />
        </ModelFileFields>
        {/* By the button, which is where one looks after sending. */}
        {error && <Notice>{error}</Notice>}
      </div>
    </Modal>
  )
}
