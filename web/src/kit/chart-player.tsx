import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Controls, Player, donFrame, wordsFor } from 'otview'
import type { ChartFiles, RemoteFile } from 'otview'
import 'otview/style.css'
import { endpoints } from './api/endpoints'
import type { ChartBase, ScoreReplay } from './api/types'
import { Button } from './components/ui/button'
import { playerAssets, playerFonts, playerDistributionRoots } from './chart-player-assets'
import { slotFromKey } from './courses'
import type { PlayerReplayResult } from './embedded-player-protocol'
import { formatLocale } from './i18n'
import { modelFile, playerModelQuery } from './player-model'
import { useLaneFigures, type LaneFiguresPlace } from './lane-figures'
import { chartKeys } from './queries/charts'
import { ReplaySummary } from './replay-summary'
import { readChartResources, type ChartFileKind } from './resource-download'
import { useSession } from './session'

// The chart playing itself, or a recorded play of it: OTView (the `otview` package), a player
// that only shows, in the page like a video. Playing the chart oneself is the Unity player's
// (embedded-player.tsx).
//
// The player has no Don of its own and no nameplate: this page hands it the site's (lane-figures.ts),
// those of the player of a recording, else the visitor's; the player says what the Don does, in time
// with the chart.

const noFiles: ChartFiles = {}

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

  // Who strikes a recording: the model its player chose. One that cannot be asked for is the
  // person who comes with the player (null); undefined while it is being asked.
  const striker = replay?.score.userId ?? ''
  const model = useQuery({ ...playerModelQuery(striker), enabled: !!striker })
  const roots = useQuery({
    queryKey: ['player-distribution-roots'],
    queryFn: playerDistributionRoots,
    staleTime: Infinity,
  })
  const strikerModel = !striker || model.isError ? null : model.data
  const rootList = roots.data
  const striking = useMemo(
    () => strikerModel && (rootList ? modelFile(strikerModel, rootList) : undefined),
    [strikerModel, rootList],
  )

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
          hands: async (download, person) =>
            (await import('otview/hands')).createHands({
              assets: playerAssets(),
              download,
              person,
            }),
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

  // Set before the recording is opened, which waits until it is known who strikes: else the
  // person who comes with the player would be fetched first, only to be replaced.
  const strikerKnown = striking !== undefined
  useEffect(() => {
    if (striking !== undefined) made?.player.setPerson(striking)
  }, [made, striking])

  // The chart and its files. The player fetches all of it at once and shows how far it has come;
  // the chart is on screen while the song and what else is large are still coming.
  useEffect(() => {
    if (!made || !source || !files || !strikerKnown) return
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
  }, [made, source, course, chartId, scenePreset, replayData, files, strikerKnown])

  // The Don and the nameplate: a recording's player's, else the visitor's own.
  const { user } = useSession()
  const person = replay
    ? { id: replay.score.userId, name: replay.nickname }
    : user && { id: user.id, name: user.nickname }
  const player = made?.player
  const place = useMemo<LaneFiguresPlace | null>(
    () =>
      player
        ? {
            frame: donFrame,
            setDon: (don) => player.setDon(don),
            setNameplate: (plate) => player.setNameplate(plate),
          }
        : null,
    [player],
  )
  useLaneFigures(place, person, family)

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
