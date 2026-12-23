import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import type { Don, Nameplate } from 'otview'
import type { Seat } from './api/types'
import { useLanePlate } from './chart-player-plate'
import type { DonLook } from './don3d/catalog'
import { readDonCatalog } from './don3d/catalog-request'
import { donLookQuery } from './don3d/look-query'
import type { DonFrame, DonRenderer } from './don3d/renderer'

// The Don beside a chart player's lane and the nameplate on it. The player (the `otview` package)
// has neither, only their places: this site draws both, into canvases the player shows in its
// picture, so a video made of the play has them too. The places are those of the site's own player
// (chart-player.tsx) or of the one in the chart editor (editor-frame.tsx).

/** Where they go: one lane of a player, or the editor's. */
export type LaneFiguresPlace = {
  setDon(don: Don | null): void
  setNameplate(plate: Nameplate | null): void
  /** How the player lays out the Don's picture (otview's donFrame). */
  frame: DonFrame
}

// The Don of somebody who has chosen nothing (the game's DonLook.Default).
const plainLook: DonLook = {
  costume: true,
  cos: 0,
  head: 0,
  body: 0,
  puchi: 0,
  paint: 0,
  background: 0,
  colors: null,
}

const plainDonQuery = {
  queryKey: ['don', 'look', ''] as const,
  queryFn: async () => ({ catalog: await readDonCatalog(), look: plainLook }),
  staleTime: Infinity,
  retry: false,
}

/**
 * Puts the Don and the nameplate of `person` there: the Don as they dressed it, the plain one for
 * nobody, who has no plate either. `place` stays the same object while it is the same place; null:
 * there is none yet. `family`: the font-family the plate is written in; empty: not known yet.
 * `seat`: whose lane it is, which the plate's badge says, and the colours of a Don without its own.
 */
export function useLaneFigures(
  place: LaneFiguresPlace | null,
  person: { id: string; name: string } | null,
  family: string,
  seat: Seat = 1,
): void {
  const wearer = person?.id ?? ''
  const wanted = place !== null
  const theirs = useQuery({ ...donLookQuery(wearer), enabled: wanted && wearer !== '' })
  const plain = useQuery({
    ...plainDonQuery,
    enabled: wanted && (wearer === '' || theirs.isError),
  })
  const don = theirs.data ?? plain.data
  const catalog = don?.catalog
  const lookKey = don ? JSON.stringify(don.look) : ''
  useEffect(() => {
    if (!place || !catalog || !lookKey) return
    let gone = false
    let renderer: DonRenderer | null = null
    // three.js comes with the renderer, so both are only fetched once there is a place.
    void import('./don3d/renderer').then(({ createDonRenderer }) => {
      if (gone) return
      try {
        renderer = createDonRenderer(document.createElement('canvas'), {
          catalog,
          root: catalog.root,
          frame: place.frame,
          // What the player asks of a Don: drawn when it says, on a canvas it reads afterwards.
          externalClock: true,
          preserveDrawingBuffer: true,
        })
      } catch {
        return // no WebGL for a second canvas: the lane without a Don
      }
      const look = JSON.parse(lookKey) as DonLook
      void renderer.setLook({ ...look, colors: look.colors ?? catalog.defaultColors[`p${seat}`] })
      place.setDon(renderer)
    })
    return () => {
      gone = true
      place.setDon(null)
      renderer?.dispose()
    }
  }, [place, catalog, lookKey, seat])

  const plate = useLanePlate(wanted ? wearer : '', person?.name ?? '', family, seat)
  useEffect(() => {
    if (!place || !plate) return
    place.setNameplate(plate)
    return () => place.setNameplate(null)
  }, [place, plate])
}
