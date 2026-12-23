import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { CheckCircleIcon, CubeFocusIcon, PersonIcon, UsersIcon } from '@phosphor-icons/react'
import { ModelStage } from '@players/components/model-stage'
import { NoteField, VisibilityMark } from '@players/components/title-form'
import { Notice } from '@players/notice'
import { playerDistributionRoots } from '@sitekit/chart-player-assets'
import { PlayerLink } from '@sitekit/components/player-link'
import { Button } from '@sitekit/components/ui/button'
import { DialogClose } from '@sitekit/components/ui/dialog'
import { Input } from '@sitekit/components/ui/input'
import { Label } from '@sitekit/components/ui/label'
import { cn } from '@sitekit/lib/utils'
import { Modal } from '@sitekit/notifications'
import { modelFile, type PlayerModel } from '@sitekit/player-model'

// What the pages that show the players' models share.

export type ModelWords = { name: string; description: string }

export const modelNameLimit = 40

export function ModelFields({
  words,
  onChange,
  disabled = false,
}: {
  words: ModelWords
  onChange: (words: ModelWords) => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  return (
    <div className="space-y-4">
      <div className="space-y-2">
        <Label htmlFor="model-name">{t('models.name')}</Label>
        <Input
          id="model-name"
          value={words.name}
          onChange={(e) => onChange({ ...words, name: e.target.value })}
          maxLength={modelNameLimit}
          disabled={disabled}
          required
        />
      </div>
      <NoteField
        id="model-description"
        label={t('models.description')}
        hint={t('models.descriptionHint')}
        value={words.description}
        onChange={(description) => onChange({ ...words, description })}
        disabled={disabled}
      />
    </div>
  )
}

/** As many cards of models across as fit. */
export const modelGrid = 'grid grid-cols-[repeat(auto-fill,minmax(min(17rem,100%),1fr))] gap-3'

/**
 * A model on a card of its own, as a title is in its catalog; null for the person who comes with
 * the player. The model itself is large, so it is only fetched and shown striking when asked for.
 */
export function ModelCard({
  model,
  inUse,
  mark,
  children,
  actions,
  onPreview,
}: {
  model: PlayerModel | null
  /** Whether it strikes in the visitor's own plays. */
  inUse: boolean
  /** What state it is in, where the models shown are not all in the same. */
  mark?: ReactNode
  children?: ReactNode
  actions?: ReactNode
  onPreview: () => void
}) {
  const { t } = useTranslation()
  const name = model?.name ?? t('models.builtIn')
  return (
    <li
      className={cn(
        'flex flex-col gap-3 rounded-[20px] bg-card p-4 shadow-elev-1',
        inUse && 'ring-2 ring-primary/40',
      )}
      data-testid="model"
    >
      <button
        type="button"
        aria-label={`${t('models.preview')} ${name}`}
        onClick={onPreview}
        className="relative flex flex-col items-center justify-center gap-1.5 rounded-2xl bg-muted/60 px-4 py-6 text-muted-foreground outline-none transition-colors hover:bg-accent hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/40"
      >
        <PersonIcon aria-hidden="true" className="size-12" />
        <span className="flex items-center gap-1 text-xs font-medium">
          <CubeFocusIcon aria-hidden="true" className="size-3.5" />
          {t('models.preview')}
        </span>
        {inUse && (
          <span className="absolute top-2 right-2 flex items-center gap-1 rounded-full bg-primary px-2 py-0.5 text-xs font-semibold text-primary-foreground">
            <CheckCircleIcon weight="fill" aria-hidden="true" className="size-3.5" />
            {t('models.inUse')}
          </span>
        )}
      </button>
      <div className="space-y-1">
        <p className="font-semibold break-words">{name}</p>
        {mark && <div className="flex flex-wrap gap-1.5">{mark}</div>}
      </div>
      {(model ? model.description : t('models.builtInHint')) && (
        <p className="text-sm break-words whitespace-pre-line">
          {model ? model.description : t('models.builtInHint')}
        </p>
      )}
      {children}
      {model && <ModelFacts model={model} />}
      {actions && <div className="mt-auto flex flex-wrap gap-2 pt-1">{actions}</div>}
    </li>
  )
}

/** Chooses a model for the player's own plays, or goes back to the person who comes with the player. */
export function UseButton({
  inUse,
  busy,
  onUse,
}: {
  inUse: boolean
  busy: boolean
  onUse: (use: boolean) => void
}) {
  const { t } = useTranslation()
  return (
    <Button
      size="sm"
      variant={inUse ? 'secondary' : 'default'}
      disabled={busy}
      onClick={() => onUse(!inUse)}
    >
      {inUse ? t('models.stop') : t('models.use')}
    </Button>
  )
}

/** How many use a model, who made it known here and how large it is. */
function ModelFacts({ model }: { model: PlayerModel }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
      <span className="flex items-center gap-1">
        <UsersIcon aria-hidden="true" className="size-3.5" />
        {t('models.users', { count: model.users })}
      </span>
      <PlayerLink id={model.creatorId} className="text-link hover:underline">
        {model.creatorName || t('profile.unknownPlayer')}
      </PlayerLink>
      <span>{(model.size / 1048576).toFixed(1)} MB</span>
    </div>
  )
}

/** A model's name, state, size, creator and description; what can be done with it at the right. */
export function ModelRow({
  model,
  pending = false,
  children,
  actions,
}: {
  model: PlayerModel
  pending?: boolean
  children?: ReactNode
  actions?: ReactNode
}) {
  return (
    <li className="space-y-3 p-4" data-testid="model">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <div className="min-w-0 space-y-1">
          <p className="font-semibold break-words">{model.name}</p>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
            <VisibilityMark title={model} pending={pending} />
            <ModelFacts model={model} />
          </div>
        </div>
        <div className="ml-auto flex flex-wrap gap-2">{actions}</div>
      </div>
      {model.description && (
        <p className="text-sm break-words whitespace-pre-line">{model.description}</p>
      )}
      {children}
    </li>
  )
}

export function Cancel({ busy }: { busy: boolean }) {
  const { t } = useTranslation()
  return (
    <DialogClose render={<Button type="button" variant="outline" />} disabled={busy}>
      {t('titles.cancel')}
    </DialogClose>
  )
}

/** Changes what a model is called and said to be; the model itself stays as it is. */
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

/** Shows a model striking the drum; null for the person who comes with the player. */
export function ModelPreview({
  model,
  onDismiss,
}: {
  model: PlayerModel | null
  onDismiss: () => void
}) {
  const { t } = useTranslation()
  const [asked] = useState(model)
  const { data: person } = useQuery({
    queryKey: ['players', 'model-file', asked?.hash ?? ''],
    queryFn: async () => asked && modelFile(asked, await playerDistributionRoots()),
    staleTime: Infinity,
  })
  return (
    <Modal
      title={asked?.name ?? t('models.builtIn')}
      onDismiss={onDismiss}
      className="sm:max-w-3xl"
      actions={
        <DialogClose render={<Button type="button" variant="outline" />}>
          {t('models.close')}
        </DialogClose>
      }
    >
      {person !== undefined && <ModelStage person={person} />}
    </Modal>
  )
}

/** Moves through a list that comes a page at a time; nothing when one page holds it all. */
export function Pages({
  page,
  of,
  onChange,
}: {
  page: number
  of: { total: number; pageSize: number } | undefined
  onChange: (page: number) => void
}) {
  const { t } = useTranslation()
  if (!of || of.total <= of.pageSize) return null
  const pages = Math.ceil(of.total / of.pageSize)
  return (
    <nav className="flex flex-wrap items-center justify-center gap-4 text-sm">
      <Button variant="outline" disabled={page <= 1} onClick={() => onChange(page - 1)}>
        {t('messages.previous')}
      </Button>
      <span>{t('messages.pagination', { page, pages })}</span>
      <Button variant="outline" disabled={page >= pages} onClick={() => onChange(page + 1)}>
        {t('messages.next')}
      </Button>
    </nav>
  )
}
