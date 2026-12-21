import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { CheckIcon, PlusIcon } from '@phosphor-icons/react'
import { Button } from '@sitekit/components/ui/button'
import { useNotification } from '@sitekit/notification-context'
import { invalidateFollowingPlaylist } from '@sitekit/queries/playlists'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type { Follows, PublicProfile } from '@players/api/types'
import { playerKeys } from '@players/queries'
import { useSession } from '@players/session'

/**
 * How many follow a player, and for someone signed in who is not them the button that follows
 * or stops: a follower is told when the player publishes a chart. Nothing while the backend
 * does not say (`follows` absent).
 */
export function FollowButton({ userId, follows }: { userId: string; follows?: Follows }) {
  const { t } = useTranslation()
  const { user, csrfToken } = useSession()
  const { notify } = useNotification()
  const client = useQueryClient()
  const [busy, setBusy] = useState(false)
  if (!follows) return null
  const toggle = () => {
    setBusy(true)
    api<Follows>(
      endpoints.userFollow(userId),
      jsonRequest(follows.followed ? 'DELETE' : 'PUT', undefined, csrfToken),
    )
      .then((next) => {
        client.setQueryData<PublicProfile>(
          playerKeys.profile(userId),
          (profile) => profile && { ...profile, follows: next },
        )
        void invalidateFollowingPlaylist()
      })
      .catch((e) => notify((e as Error).message, 'error'))
      .finally(() => setBusy(false))
  }
  return (
    <span className="inline-flex items-center gap-3">
      <span className="text-muted-foreground text-sm tabular-nums" data-testid="follower-count">
        {t('follow.followers', { n: follows.followers })}
      </span>
      {user && user.id !== userId && (
        <Button
          variant={follows.followed ? 'secondary' : 'default'}
          disabled={busy}
          aria-pressed={follows.followed}
          title={follows.followed ? t('follow.unfollow') : undefined}
          onClick={toggle}
        >
          {follows.followed ? <CheckIcon /> : <PlusIcon />}
          {t(follows.followed ? 'follow.following' : 'follow.follow')}
        </Button>
      )}
    </span>
  )
}
