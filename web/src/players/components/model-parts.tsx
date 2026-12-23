import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { UsersIcon } from '@phosphor-icons/react'
import { ModelStage } from '@players/components/model-stage'
import { NoteField, VisibilityMark } from '@players/components/title-form'
import { playerDistributionRoots } from '@sitekit/chart-player-assets'
import { PlayerLink } from '@sitekit/components/player-link'
import { Button } from '@sitekit/components/ui/button'
import { DialogClose } from '@sitekit/components/ui/dialog'
import { Input } from '@sitekit/components/ui/input'
import { Label } from '@sitekit/components/ui/label'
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
  const { t } = useTranslation()
  return (
    <li className="space-y-3 p-4" data-testid="model">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <div className="min-w-0 space-y-1">
          <p className="font-semibold break-words">{model.name}</p>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
            <VisibilityMark title={model} pending={pending} />
            <PlayerLink id={model.creatorId} className="text-link hover:underline">
              {model.creatorName || t('profile.unknownPlayer')}
            </PlayerLink>
            <span className="flex items-center gap-1">
              <UsersIcon aria-hidden="true" className="size-3.5" />
              {t('models.users', { count: model.users })}
            </span>
            <span>{(model.size / 1048576).toFixed(1)} MB</span>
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
