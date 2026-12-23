import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { Seat } from './api/types'
import { plateOf } from './components/profile-plate'
import { LanePlate } from './lane-plate'
import { layersOf } from './nameplate-layers'

// The nameplate on the chart player's lane: the site's own, drawn as the game draws a plate
// (lane-plate.ts), which the player shows where the game's lane has it, in its picture. As in the
// game, somebody without a title or a 段位 has the plain plate with their name; there is no plate
// before it is known what they wear, nor for nobody (`userId` empty).

/** The plate of `userId` named `name`, for the player's setNameplate; null until it is known. */
export function useLanePlate(
  userId: string,
  name: string,
  family: string,
  seat: Seat = 1,
): LanePlate | null {
  const { i18n } = useTranslation()
  const worn = useQuery({
    queryKey: ['nameplate', userId],
    queryFn: () => plateOf(userId),
    staleTime: Infinity,
    enabled: userId !== '',
  })
  const language = i18n.resolvedLanguage === 'zh-Hans' ? 'zh-Hans' : (i18n.resolvedLanguage ?? '')
  const known = userId !== '' && worn.data !== undefined
  const { title = null, dan = null } = worn.data ?? {}
  // What the plate looks like, as a key: a new plate is made only when that changes.
  const look = known
    ? JSON.stringify({
        name,
        title: title
          ? { name: title.nameTranslations?.[language] || title.name, layers: layersOf(title) }
          : null,
        dan: dan ? { index: dan.index, gold: dan.gold, combo: dan.combo ?? 0 } : null,
      })
    : ''
  const [plate, setPlate] = useState<LanePlate | null>(null)
  useEffect(() => {
    if (!look || !family) return
    const made = new LanePlate(JSON.parse(look), family, seat)
    setPlate(made)
    return () => {
      made.dispose()
      setPlate(null)
    }
  }, [look, family, seat])
  return plate
}
