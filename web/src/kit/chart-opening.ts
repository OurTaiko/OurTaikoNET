import type { Chart, Controls, Player, Result } from 'otview'
import type { Seat } from './api/types'

/** A chart player on the page, with its controls. */
export type MadePlayer = {
  player: Pick<Player, 'open' | 'replace' | 'pause' | 'seek' | 'begin' | 'state' | 'setHandsSeat'>
  controls: Pick<Controls, 'setLoading' | 'setNote' | 'opened'>
  /** What was opened last, but for the course of it. */
  opened: string
  /** It has been destroyed: another is made in its place, or the page is left. */
  gone: boolean
}

/**
 * Opens `chart` in the player, the virtual hands on `seat` until whoever watches says otherwise.
 * `what` names all of the chart but the course: another course of what is open already keeps its
 * song, its stage and the rest of its files. Returns what gives it up, for something else to be
 * opened.
 *
 * One of these follows, and none once it is given up or the player is gone:
 * `onOpened`, with how the player judged the recordings again, 1P's first (none for the chart
 * playing itself); `onSecondFailed`, where two recordings could not be shown together; else
 * `onFailed`.
 */
export function openChart(
  made: MadePlayer,
  chart: Chart,
  what: string,
  seat: Seat,
  on: {
    onOpened: (results: Result[]) => void
    onSecondFailed?: () => void
    onFailed: (reason: unknown) => void
  },
): () => void {
  const { player, controls } = made
  let stale = false
  // A player that is gone rejects what it was opening: that says nothing of the chart.
  const over = () => stale || made.gone
  const open = async () => {
    // (A video being made of it is given up for the other course, which only `open` does.)
    if (made.opened === what && !player.state.exporting) {
      await player.replace(chart)
      player.seek(player.begin)
    } else {
      made.opened = ''
      await player.open(chart)
      made.opened = what
    }
    if (over()) return
    controls.opened()
    const { result, second } = player.state
    on.onOpened(chart.replay && result ? [result, ...(second?.result ? [second.result] : [])] : [])
  }
  if (!made.gone) {
    controls.setLoading(true)
    player.setHandsSeat(seat)
    void open().catch((reason: unknown) => {
      if (over()) return
      if (chart.second && on.onSecondFailed) return on.onSecondFailed()
      controls.setLoading(false)
      controls.setNote('')
      on.onFailed(reason)
    })
  }
  return () => {
    stale = true
    player.pause()
  }
}
