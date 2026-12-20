import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { NameplateArt, plateCanvas, plateView } from './components/nameplate-art'
import { plateOf } from './components/profile-plate'
import { danNames } from './dan-names'
import { layersOf } from './nameplate-layers'
import { PlateClock } from './nameplate-renderer'

// The nameplate on the chart player's lane: the site's own (NameplateArt, drawn as the game draws
// a plate), which the player lays where the game's lane has it. The player gives the element
// this is rendered into the box of the game's whole 408x96 plate canvas (otview's
// nameplateFrame); NameplateArt is the part of that canvas the plate's art covers, so it is put
// at that part of the box. As in the game, somebody without a title or a 段位 has the plain plate
// with their name; the plate is not shown before it is known what they wear. What moves on it
// (a title's effect) goes by the clock it is given, the chart's: in the game it never stops, but
// this is a player that can be paused, and then nothing in its picture moves.
const at = {
  left: `${(plateView.x / plateCanvas.w) * 100}%`,
  top: `${(plateView.y / plateCanvas.h) * 100}%`,
  width: `${(plateView.w / plateCanvas.w) * 100}%`,
}

export function LanePlate({
  userId,
  name,
  clock,
}: {
  userId: string
  name: string
  clock: () => number
}) {
  const { i18n } = useTranslation()
  const worn = useQuery({
    queryKey: ['nameplate', userId],
    queryFn: () => plateOf(userId),
    staleTime: Infinity,
  })
  if (worn.data === undefined) return null
  const { title = null, dan = null } = worn.data ?? {}
  const language = i18n.resolvedLanguage === 'zh-Hans' ? 'zh-Hans' : (i18n.resolvedLanguage ?? '')
  return (
    // The player's own type is for its controls: the plate is written in the site's.
    <div className="absolute font-sans font-normal normal-nums" style={at}>
      <PlateClock value={clock}>
        <NameplateArt
          name={name}
          title={
            title
              ? { name: title.nameTranslations?.[language] || title.name, layers: layersOf(title) }
              : null
          }
          dan={
            dan
              ? {
                  index: dan.index,
                  gold: dan.gold,
                  combo: dan.combo ?? 0,
                  label: danNames[dan.index] ?? '',
                }
              : null
          }
          className="max-w-none!"
        />
      </PlateClock>
    </div>
  )
}
