import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Controls, Player, donFrame, wordsFor } from 'otview'
import 'otview/style.css'
import type { ChartBase, ScoreReplay } from './api/types'
import { Button } from './components/ui/button'
import { playerAssets, playerFonts, playerDistributionRoots } from './chart-player-assets'
import { useLanePlate } from './chart-player-plate'
import { slotFromKey } from './courses'
import type { DonLook } from './don3d/catalog'
import { readDonCatalog } from './don3d/catalog-request'
import { donLookQuery } from './don3d/look-query'
import type { DonRenderer } from './don3d/renderer'
import type { PlayerReplayResult } from './embedded-player-protocol'
import { formatLocale } from './i18n'
import { ReplaySummary } from './replay-summary'
import { pathResource, readChartResources, verifiedResource } from './resource-download'
import { useSession } from './session'

// The chart playing itself, or a recorded play of it: OTView (the `otview` package), a player
// that only shows, in the page like a video. Playing the chart oneself is the Unity player's
// (embedded-player.tsx).
//
// The player has no Don of its own: this page makes one with the site's renderer and hands it
// over. It wears what the player of a recording chose, else what the visitor did, else nothing
// chosen; the player says what it does, in time with the chart. The nameplate on the lane is the
// site's too, of the same person: a recording's player, else the visitor; nobody, no plate. Both
// are drawn into canvases the player shows in its picture, so a video the player makes of the
// play (its controls' settings) has them.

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

// The song's audio from its path in the chart's manifest, so a mainland visitor takes it from
// the mirror (the canonical root once that fails). Null when the chart has none to give.
async function audioOf(chartId: string, signal: AbortSignal): Promise<ArrayBuffer | null> {
  const resources = await readChartResources(chartId, signal)
  if (!resources?.audio) return null
  return verifiedResource(await pathResource(resources.audio.path), signal)
}

type Made = { player: Player; controls: Controls }

export default function ChartPlayer({
  chart,
  source,
  course,
  replay,
}: {
  chart: ChartBase
  // The chart's TJA text.
  source: string
  // The block to show, by its slot key (courses.ts).
  course: string
  // A recorded play of that block to show instead of the chart playing itself.
  replay?: ScoreReplay | null
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? 'en'
  const locale = formatLocale(i18n.resolvedLanguage)
  const box = useRef<HTMLDivElement>(null)
  const [made, setMade] = useState<Made | null>(null)
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const [result, setResult] = useState<PlayerReplayResult | null>(null)
  // The site's type, as the page around the player is written in: the lane's words and the plate's.
  const [family, setFamily] = useState('')
  const chartId = chart.id
  const replayData = replay ? JSON.stringify(replay.replay) : ''

  // The player and its controls, in an element of their own that leaves the page with them.
  useEffect(() => {
    const parent = box.current
    if (!parent) return
    const host = document.createElement('div')
    host.style.cssText = 'position:absolute;inset:0'
    parent.append(host)
    const controls = new Controls(host, wordsFor(language), { keys: 'player' })
    let gone = false
    let player: Player | null = null
    setError('')
    const fonts = playerFonts(parent)
    setFamily(fonts.title)
    void playerDistributionRoots()
      .then((distributionRoot) =>
        Player.create(host, {
          assets: playerAssets(),
          distributionRoot,
          fonts,
          // The person who strikes a recorded play: fetched when a recording first shows them.
          hands: async () => (await import('otview/hands')).createHands({ assets: playerAssets() }),
        }),
      )
      .then((created) => {
        if (gone) return created.destroy()
        player = created
        controls.attach(created)
        setMade({ player: created, controls })
      })
      .catch((reason: unknown) => {
        if (!gone) setError(reason instanceof Error ? reason.message : String(reason))
      })
    return () => {
      gone = true
      setMade(null)
      controls.destroy()
      player?.destroy()
      host.remove()
    }
  }, [language, attempt])

  // The chart, then its song: the chart is on screen while the audio is still coming.
  useEffect(() => {
    if (!made || !source) return
    const { player, controls } = made
    const words = wordsFor(language)
    const { course: name, side } = slotFromKey(course)
    const abort = new AbortController()
    let stale = false
    setResult(null)
    setError('')
    controls.setLoading(true)
    controls.setNote(words.loading)
    void (async () => {
      await player.open({ text: source, course: name, side, replay: replayData || null })
      if (stale) return
      controls.opened()
      const whole = player.state.result
      if (replayData && whole)
        setResult({
          score: whole.score,
          good: whole.good,
          ok: whole.ok,
          bad: whole.bad,
          drumroll: whole.rolls,
          maxCombo: whole.maxCombo,
          hits: whole.hits,
          early: whole.early,
          late: whole.late,
          meanMs: whole.meanMs,
          deviationMs: whole.deviationMs,
        })
      if (!player.audible) return
      controls.setNote(words.loadingAudio)
      const bytes = await audioOf(chartId, abort.signal).catch(() => null)
      if (stale) return
      const heard = bytes ? await player.setMusic(bytes) : false
      if (!stale) controls.setNote(heard ? '' : words.noAudio)
    })().catch((reason: unknown) => {
      if (stale) return
      controls.setLoading(false)
      controls.setNote('')
      setError(reason instanceof Error ? reason.message : String(reason))
    })
    return () => {
      stale = true
      abort.abort()
      player.pause()
    }
  }, [made, source, course, chartId, replayData, language])

  // The Don: a recording's player's, else the visitor's own, else the plain one.
  const { user } = useSession()
  const wearer = replay?.score.userId ?? user?.id ?? ''
  const theirs = useQuery({ ...donLookQuery(wearer), enabled: wearer !== '' })
  const plain = useQuery({ ...plainDonQuery, enabled: wearer === '' || theirs.isError })
  const don = theirs.data ?? plain.data
  const catalog = don?.catalog
  const lookKey = don ? JSON.stringify(don.look) : ''
  const player = made?.player
  useEffect(() => {
    if (!player || !catalog || !lookKey) return
    let gone = false
    let renderer: DonRenderer | null = null
    // three.js comes with the renderer, so both are only fetched once the lane is up.
    void import('./don3d/renderer').then(({ createDonRenderer }) => {
      if (gone) return
      try {
        renderer = createDonRenderer(document.createElement('canvas'), {
          catalog,
          root: catalog.root,
          frame: donFrame,
          // What the player asks of a Don: drawn when it says, on a canvas it reads afterwards.
          externalClock: true,
          preserveDrawingBuffer: true,
        })
      } catch {
        return // no WebGL for a second canvas: the lane without a Don
      }
      void renderer.setLook(JSON.parse(lookKey) as DonLook)
      player.setDon(renderer)
    })
    return () => {
      gone = true
      player.setDon(null)
      renderer?.dispose()
    }
  }, [player, catalog, lookKey])

  // The nameplate, drawn by this page into a canvas that the player shows on its lane.
  const plateOwner = replay
    ? { id: replay.score.userId, name: replay.nickname }
    : user
      ? { id: user.id, name: user.nickname }
      : null
  const plate = useLanePlate(plateOwner?.id ?? '', plateOwner?.name ?? '', family)
  useEffect(() => {
    if (!player || !plate) return
    player.setNameplate(plate)
    return () => player.setNameplate(null)
  }, [player, plate])

  return (
    <section className="space-y-4" aria-label={t('messages.chartPreview')}>
      {replay && (
        <p className="text-sm font-semibold" data-testid="replay-heading">
          {t('messages.replayOf', {
            player: replay.nickname,
            score: replay.score.score.toLocaleString(locale),
          })}
        </p>
      )}
      {error && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          <span>
            {t('messages.playerFailed')} ({error})
          </span>
          <Button variant="outline" onClick={() => setAttempt((n) => n + 1)}>
            {t('messages.reload')}
          </Button>
        </div>
      )}
      <div
        ref={box}
        className="relative aspect-video w-full overflow-hidden rounded-xl border bg-black"
        data-testid="chart-player"
      />
      {replay && result && <ReplaySummary replay={replay} result={result} locale={locale} />}
    </section>
  )
}
