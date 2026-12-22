import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Controls, Player, donFrame, wordsFor } from 'otview'
import type { ChartFiles, RemoteFile } from 'otview'
import 'otview/style.css'
import { endpoints } from './api/endpoints'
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
import { chartKeys } from './queries/charts'
import { ReplaySummary } from './replay-summary'
import { readChartResources, type ChartFileKind } from './resource-download'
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

const noFiles: ChartFiles = {}

const plainDonQuery = {
  queryKey: ['don', 'look', ''] as const,
  queryFn: async () => ({ catalog: await readDonCatalog(), look: plainLook }),
  staleTime: Infinity,
  retry: false,
}

// The files the chart comes with, by where they are, for the player to fetch: on the visitor's
// root, so a mainland visitor takes them from the mirror, then on the canonical one.
async function filesOf(chartId: string, address: string, signal: AbortSignal): Promise<ChartFiles> {
  const resources = (await readChartResources(chartId, signal, address)) ?? {}
  const roots = await playerDistributionRoots()
  const file = (kind: ChartFileKind): RemoteFile | null => {
    const resource = resources[kind]
    if (!resource) return null
    const { path, size, sha256 } = resource
    return { urls: roots.map((root) => root + path), size, sha256 }
  }
  const lyrics = file('lyrics')
  return {
    music: file('audio'),
    movie: file('movie'),
    picture: file('bgimage'),
    lyrics: lyrics && [{ ...lyrics, name: `lyrics.${resources.lyrics?.format ?? 'lrc'}` }],
  }
}

type Made = {
  player: Player
  controls: Controls
  // What was opened last, but for the course of it.
  opened: string
}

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
  const scenePreset = chart.scenePreset
  const replayData = replay ? JSON.stringify(replay.replay) : ''

  // Asked while the player is being made. A list that cannot be read: the chart without its files.
  const address = endpoints.resources(chartId)
  const { audioHash, movieHash, bgimageHash, lyricsHash } = chart
  const listed = useQuery({
    queryKey: [
      ...chartKeys.all(),
      'player-files',
      chartId,
      [audioHash, movieHash, bgimageHash, lyricsHash],
    ],
    queryFn: ({ signal }) => filesOf(chartId, address, signal),
    staleTime: Infinity,
    retry: false,
  })
  const files = listed.isError ? noFiles : listed.data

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
          hands: async (download) =>
            (await import('otview/hands')).createHands({ assets: playerAssets(), download }),
        }),
      )
      .then((created) => {
        if (gone) return created.destroy()
        player = created
        controls.attach(created)
        setMade({ player: created, controls, opened: '' })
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

  // The chart and its files. The player fetches all of it at once and shows how far it has come;
  // the chart is on screen while the song and what else is large are still coming.
  useEffect(() => {
    if (!made || !source || !files) return
    const { player, controls } = made
    const { course: name, side } = slotFromKey(course)
    let stale = false
    setResult(null)
    setError('')
    controls.setLoading(true)
    const chosen = {
      text: source,
      course: name,
      side,
      replay: replayData || null,
      // The stage the chart names, as the game plays it on; none, or one the stage's catalog
      // does not have, is a random one.
      scene: scenePreset,
      files,
    }
    // Another course of what is there: its song, its stage and the rest of its files stay.
    const what = JSON.stringify([chartId, scenePreset, replayData, files])
    void (async () => {
      // (A video being made of it is given up for the other course, which only `open` does.)
      if (made.opened === what && !player.state.exporting) {
        await player.replace(chosen)
        player.seek(player.begin)
      } else {
        made.opened = ''
        await player.open(chosen)
        made.opened = what
      }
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
    })().catch((reason: unknown) => {
      if (stale) return
      controls.setLoading(false)
      controls.setNote('')
      setError(reason instanceof Error ? reason.message : String(reason))
    })
    return () => {
      stale = true
      player.pause()
    }
  }, [made, source, course, chartId, scenePreset, replayData, files])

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
