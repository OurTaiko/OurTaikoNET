import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Controls, Player, donFrame, wordsFor } from 'otview'
import type { ChartFiles, RemoteFile, Result } from 'otview'
import 'otview/style.css'
import { endpoints } from './api/endpoints'
import type { ChartBase, ScoreReplay, Seat } from './api/types'
import { Button } from './components/ui/button'
import { playerAssets, playerFonts, playerDistributionRoots } from './chart-player-assets'
import { slotFromKey, slotKey } from './courses'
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
// with the chart. A play by two is shown on two lanes, each with its own player's.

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

// The play as the player judged it again from its recording.
const judgedAgain = (whole: Result): PlayerReplayResult => ({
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

// Who strikes a recording: the model its player chose. One that cannot be asked for is the
// person who comes with the player (null), and so is nobody's; undefined while it is being asked.
function useStriker(userId: string): RemoteFile | null | undefined {
  const model = useQuery({ ...playerModelQuery(userId), enabled: !!userId })
  const roots = useQuery({
    queryKey: ['player-distribution-roots'],
    queryFn: playerDistributionRoots,
    staleTime: Infinity,
  })
  const chosen = !userId || model.isError ? null : model.data
  const rootList = roots.data
  return useMemo(
    () => chosen && (rootList ? modelFile(chosen, rootList) : undefined),
    [chosen, rootList],
  )
}

// A seat's lane in the player; null while there is no player.
function useLanePlace(player: Player | undefined, seat: Seat): LaneFiguresPlace | null {
  return useMemo(
    () =>
      player
        ? {
            frame: donFrame,
            setDon: (don) => player.setDon(don, seat),
            setNameplate: (plate) => player.setNameplate(plate, seat),
          }
        : null,
    [player, seat],
  )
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
  second,
  seat = 1,
  onSecondFailed,
}: {
  chart: ChartBase
  // The chart's TJA text.
  source: string
  // The block to show, by its slot key (courses.ts).
  course: string
  // A recorded play of that block to show instead of the chart playing itself.
  replay?: ScoreReplay | null
  // The recording made together with it: `replay` is then the 1P's and this the 2P's, on a lane
  // of its own below.
  second?: ScoreReplay | null
  // Of a play by two, whom the virtual hands show at first.
  seat?: Seat
  // The two could not be shown together; `replay` alone may be.
  onSecondFailed?: () => void
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? 'en'
  const locale = formatLocale(i18n.resolvedLanguage)
  const box = useRef<HTMLDivElement>(null)
  const [made, setMade] = useState<Made | null>(null)
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  // Of the recordings shown, 1P's first.
  const [results, setResults] = useState<PlayerReplayResult[]>([])
  // The site's type, as the page around the player is written in: the lane's words and the plate's.
  const [family, setFamily] = useState('')
  const chartId = chart.id
  const scenePreset = chart.scenePreset
  const replayData = replay ? JSON.stringify(replay.replay) : ''
  const secondData = second ? JSON.stringify(second.replay) : ''
  const secondCourse = second ? slotKey(second.score) : ''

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

  const striking = useStriker(replay?.score.userId ?? '')
  const secondStriking = useStriker(second?.score.userId ?? '')
  const secondFailed = useRef(onSecondFailed)
  useEffect(() => {
    secondFailed.current = onSecondFailed
  })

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
  const strikersKnown = striking !== undefined && secondStriking !== undefined
  useEffect(() => {
    if (striking !== undefined) made?.player.setPerson(striking)
  }, [made, striking])
  useEffect(() => {
    if (secondStriking !== undefined) made?.player.setPerson(secondStriking, 2)
  }, [made, secondStriking])

  // The chart and its files. The player fetches all of it at once and shows how far it has come;
  // the chart is on screen while the song and what else is large are still coming.
  useEffect(() => {
    if (!made || !source || !files || !strikersKnown) return
    const { player, controls } = made
    let stale = false
    setResults([])
    setError('')
    controls.setLoading(true)
    const chosen = {
      text: source,
      ...slotFromKey(course),
      replay: replayData || null,
      ...(secondData && { second: { ...slotFromKey(secondCourse), replay: secondData } }),
      // The stage the chart names, as the game plays it on; none, or one the stage's catalog
      // does not have, is a random one.
      scene: scenePreset,
      files,
    }
    // From here on whoever watches says whose hands are seen, until something else is opened.
    player.setHandsSeat(seat)
    // Another course of what is there: its song, its stage and the rest of its files stay.
    const what = JSON.stringify([chartId, scenePreset, replayData, secondCourse, secondData, files])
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
      const { result, second: below } = player.state
      if (replayData && result)
        setResults([result, ...(below?.result ? [below.result] : [])].map(judgedAgain))
    })().catch((reason: unknown) => {
      if (stale) return
      if (secondData && secondFailed.current) return secondFailed.current()
      controls.setLoading(false)
      controls.setNote('')
      setError(reason instanceof Error ? reason.message : String(reason))
    })
    return () => {
      stale = true
      player.pause()
    }
  }, [
    made,
    source,
    course,
    chartId,
    scenePreset,
    replayData,
    secondData,
    secondCourse,
    seat,
    files,
    strikersKnown,
  ])

  // The Don and the nameplate: a recording's player's, else the visitor's own.
  const { user } = useSession()
  const person = replay
    ? { id: replay.score.userId, name: replay.nickname }
    : user && { id: user.id, name: user.nickname }
  const place = useLanePlace(made?.player, 1)
  const placeBelow = useLanePlace(made?.player, 2)
  useLaneFigures(place, person, family)
  useLaneFigures(
    second ? placeBelow : null,
    second ? { id: second.score.userId, name: second.nickname } : null,
    family,
    2,
  )
  const shown = [replay, second].filter((one) => !!one)

  return (
    <section className="space-y-4" aria-label={t('messages.chartPreview')}>
      {shown.map((one) => (
        <p
          key={one.score.id}
          className="text-sm font-semibold wrap-anywhere"
          data-testid="replay-heading"
        >
          {t('messages.replayOf', {
            player: one.nickname,
            score: one.score.score.toLocaleString(locale),
          })}
        </p>
      ))}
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
      {results.length === shown.length &&
        shown.map((one, i) => (
          <ReplaySummary
            key={one.score.id}
            replay={one}
            result={results[i]}
            locale={locale}
            named={shown.length > 1}
          />
        ))}
    </section>
  )
}
