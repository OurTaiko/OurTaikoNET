import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CornersOutIcon } from '@phosphor-icons/react'
import { Button } from './components/ui/button'
import { Slider } from './components/ui/slider'
import type { ChartBase, ScoreReplay } from './api/types'
import { formatLocale } from './i18n'
import { canonicalPlayerUrl, resolvePlayerUrl } from './embedded-player-source'
import { askSource } from './distribution'
import { PlayerAudioLoad, type PlayerFiles } from './embedded-player-audio'
import { pathResource, readChartResources } from './resource-download'
import {
  defaultDrumVolume,
  isPlayerMessage,
  playerChannel,
  playerDrumVolume,
  playerReplayResult,
  type PlayerMode,
  type PlayerReplayResult,
} from './embedded-player-protocol'

// The chart's audio and movie for the player: from their paths in the chart's manifest, so a
// mainland visitor takes them from the mirror (the canonical root once that fails).
async function playerFiles(
  chartId: string,
  hasMovie: boolean,
  signal: AbortSignal,
): Promise<PlayerFiles> {
  const resources = await readChartResources(chartId, signal)
  if (!resources?.audio) throw new Error('RESOURCES_UNAVAILABLE')
  const movie = hasMovie && resources.movie ? await pathResource(resources.movie.path) : undefined
  return { audio: await pathResource(resources.audio.path), movie }
}

// `replay`: a recorded play of this block to show instead of practice or the chart alone; the
// other two modes close it (onReplayClose).
/**
 * Turns a phone on its side for the fullscreen player. Only some browsers can (and only in
 * fullscreen); where they cannot the player still shows upright, so a refusal is not an error.
 */
function turnLandscape() {
  const orientation = screen.orientation as ScreenOrientation & {
    lock?: (orientation: 'landscape') => Promise<void>
  }
  void orientation?.lock?.('landscape').catch(() => {})
}

export default function EmbeddedPlayer({
  chart,
  source,
  course,
  replay,
  onReplayClose,
  replayOnly = false,
  playRequest = 0,
}: {
  chart: ChartBase
  source: string
  course: string
  replay?: ScoreReplay | null
  onReplayClose?: () => void
  // The recording is all this player is for (a play's own page): no practice, no chart alone.
  replayOnly?: boolean
  // Counts the presses of the page's own play button: each opens practice, unless the player
  // is already open on practice or the chart alone.
  playRequest?: number
}) {
  const { t, i18n } = useTranslation()
  const locale = formatLocale(i18n.resolvedLanguage)
  const replayData = replay ? JSON.stringify(replay.replay) : ''
  const replayId = replay?.score.id ?? ''
  const [replayResult, setReplayResult] = useState<PlayerReplayResult | null>(null)
  const chartId = chart.id
  const audioType = chart.audioName.split('.').pop()?.toLowerCase() || 'ogg'
  const hasMovie = Boolean(chart.movieHash)
  const iframe = useRef<HTMLIFrameElement>(null)
  const request = useRef('')
  const audioLoad = useRef<PlayerAudioLoad | null>(null)
  const [mode, setMode] = useState<PlayerMode | null>(null)
  // A finger, not keys: the help names the pads, and fullscreen is the main button.
  const [touch] = useState(() => !!window.matchMedia?.('(pointer: coarse)').matches)
  const [ready, setReady] = useState(false)
  const [status, setStatus] = useState('idle')
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const [drumVolume, setDrumVolume] = useState(defaultDrumVolume)
  const drumVolumeRef = useRef(defaultDrumVolume)
  const [playerUrl, setPlayerUrl] = useState('')
  const playerOrigin = playerUrl ? new URL(playerUrl).origin : window.location.origin
  const opened = mode !== null
  // A recording opens the player on it; taking it away leaves a player that showed it closed.
  useEffect(() => {
    setReplayResult(null)
    setMode((current) => (replayId ? 'replay' : current === 'replay' ? null : current))
    if (!replayId) {
      setStatus((current) => (current === 'finished' ? 'idle' : current))
    }
  }, [replayId])
  useEffect(() => {
    if (playRequest) setMode((current) => current ?? 'practice')
  }, [playRequest])

  useEffect(() => {
    if (!opened) return
    const controller = new AbortController()
    const timeout = window.setTimeout(() => controller.abort(), 30_000)
    async function resolvePlayer() {
      try {
        // The manifest and its build both come from the visitor's root (the mirror's CDN keeps
        // the manifest 60 seconds); the canonical pair is used if the mirror's manifest fails.
        const source = await askSource()
        const resolve = (root: string) =>
          resolvePlayerUrl({
            manifestUrl: `${root}player-build.json`,
            parentOrigin: window.location.origin,
            signal: controller.signal,
          })
        let url: string
        try {
          url = await resolve(source.baseUrl)
        } catch (error) {
          if (source.baseUrl === source.canonicalBaseUrl || controller.signal.aborted) throw error
          url = await resolve(source.canonicalBaseUrl)
        }
        if (!controller.signal.aborted) setPlayerUrl(url)
      } catch {
        if (!disposed) {
          setError('PLAYER_MANIFEST_UNAVAILABLE')
          setStatus('error')
        }
      } finally {
        window.clearTimeout(timeout)
      }
    }
    let disposed = false
    void resolvePlayer()
    return () => {
      disposed = true
      controller.abort()
      window.clearTimeout(timeout)
    }
  }, [opened, attempt])
  const retryPlayerOrigin = useCallback(() => {
    if (!playerUrl) return false
    const canonical = canonicalPlayerUrl(playerUrl)
    if (canonical === playerUrl) return false
    setPlayerUrl(canonical)
    setReady(false)
    return true
  }, [playerUrl])
  useEffect(() => {
    if (!opened || !playerUrl || ready || canonicalPlayerUrl(playerUrl) === playerUrl) return
    // Only a mirror that never starts the player (a missing object shows OSS's own page) is
    // left for the origin; a slow mainland download of the ~40 MB build is not.
    const timeout = window.setTimeout(retryPlayerOrigin, 90_000)
    return () => window.clearTimeout(timeout)
  }, [opened, playerUrl, ready, retryPlayerOrigin])
  const send = useCallback(
    (type: string) => {
      iframe.current?.contentWindow?.postMessage(
        { channel: playerChannel, type, requestId: request.current },
        playerOrigin,
      )
    },
    [playerOrigin],
  )
  const sendDrumVolume = useCallback(
    (volume: number) => {
      iframe.current?.contentWindow?.postMessage(
        playerDrumVolume(request.current, volume),
        playerOrigin,
      )
    },
    [playerOrigin],
  )

  useEffect(() => {
    function receive(event: MessageEvent) {
      if (!isPlayerMessage(event, iframe.current?.contentWindow ?? null, playerOrigin)) return
      const data = event.data
      if (data.type === 'ready') {
        // A new or reloaded player starts at the default; keep the chosen volume.
        sendDrumVolume(drumVolumeRef.current)
        setReady(true)
        return
      }
      if (data.requestId && data.requestId !== request.current) return
      if (audioLoad.current?.receive(data)) return
      if (data.type === 'error') {
        if (!ready && retryPlayerOrigin()) return
        setError(
          data.payload?.detail
            ? `${data.payload.code}: ${data.payload.detail}`
            : data.payload?.code || 'PLAYER_ERROR',
        )
        setStatus('error')
      } else if (data.type === 'exit') {
        audioLoad.current?.dispose()
        setMode(null)
        setPlayerUrl('')
        setReady(false)
        setStatus('idle')
      } else if (['loading', 'loaded', 'finished'].includes(data.type)) {
        if (data.type === 'finished') setReplayResult(playerReplayResult(data.payload))
        setStatus(data.type)
      }
    }
    window.addEventListener('message', receive)
    return () => window.removeEventListener('message', receive)
  }, [playerOrigin, sendDrumVolume, ready, retryPlayerOrigin])

  useEffect(() => {
    if (!ready || !mode || !source || (mode === 'replay' && !replayData)) return
    const load = new PlayerAudioLoad({
      files: (signal) => playerFiles(chartId, hasMovie, signal),
      chartText: source,
      course,
      mode,
      replayData: mode === 'replay' ? replayData : undefined,
      audioType,
      post: (message, transfer) => {
        const target = iframe.current?.contentWindow
        if (!target) throw new Error('PLAYER_UNAVAILABLE')
        target.postMessage(message, playerOrigin, transfer)
      },
      onRequest: (id) => {
        request.current = id
        setError('')
        setStatus('loading')
      },
      onError: (code) => {
        setError(code)
        setStatus('error')
      },
    })
    audioLoad.current = load
    void load.start()
    return () => {
      load.dispose()
      if (audioLoad.current === load) audioLoad.current = null
      request.current = ''
    }
  }, [ready, mode, source, chartId, course, playerOrigin, audioType, hasMovie, replayData])

  useEffect(() => {
    if (!mode || ready || error) return
    const timeout = window.setTimeout(() => {
      setError('PLAYER_BOOT_TIMEOUT')
      setStatus('error')
    }, 120_000)
    return () => window.clearTimeout(timeout)
  }, [mode, ready, error, attempt])

  function choose(value: PlayerMode) {
    if (mode && mode !== value) send('pause')
    if (replay) onReplayClose?.()
    setReplayResult(null)
    setMode(value)
  }
  function reload() {
    audioLoad.current?.dispose()
    setPlayerUrl('')
    setReady(false)
    setError('')
    setStatus('loading')
    setAttempt((n) => n + 1)
  }
  return (
    <section className="space-y-4" aria-label={t('messages.playerTab')}>
      <div className="flex flex-wrap items-center gap-2">
        {!replayOnly && (
          <>
            <Button
              variant={mode === 'practice' ? 'default' : 'outline'}
              disabled={!source || status === 'loading'}
              onClick={() => choose('practice')}
            >
              {t('messages.playerPractice')}
            </Button>
            <Button
              variant={mode === 'auto' ? 'default' : 'outline'}
              disabled={!source || status === 'loading'}
              onClick={() => choose('auto')}
            >
              {t('messages.playerWatch')}
            </Button>
          </>
        )}
        {/* A play's page closes the recording itself. */}
        {mode && !replayOnly && (
          <Button
            variant="ghost"
            onClick={() => {
              audioLoad.current?.dispose()
              send('unload')
              setMode(null)
              setPlayerUrl('')
              setReady(false)
              setStatus('idle')
              setError('')
              setReplayResult(null)
              if (replay) onReplayClose?.()
            }}
          >
            {t('messages.playerClose')}
          </Button>
        )}
      </div>
      {replay && mode === 'replay' && (
        <p className="text-sm font-semibold" data-testid="replay-heading">
          {t('messages.replayOf', {
            player: replay.nickname,
            score: replay.score.score.toLocaleString(locale),
          })}
        </p>
      )}
      <p className="text-sm text-muted-foreground">
        {mode === 'replay'
          ? t('messages.replayHelp')
          : touch
            ? t('messages.playerHelpTouch')
            : t('messages.playerHelp')}
      </p>
      {error && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          <span>
            {t('messages.playerFailed')} ({error})
          </span>
          <Button variant="outline" onClick={reload}>
            {t('messages.reload')}
          </Button>
        </div>
      )}
      {mode && document.fullscreenEnabled && (
        <Button
          // On a phone the player in the page is too small to play: fullscreen is the way in.
          variant={touch ? 'default' : 'outline'}
          className={touch ? 'w-full sm:w-auto' : undefined}
          onClick={() => {
            void iframe.current
              ?.requestFullscreen()
              .then(turnLandscape)
              .catch(() => setError('FULLSCREEN_UNAVAILABLE'))
          }}
        >
          <CornersOutIcon aria-hidden="true" />
          {t('messages.playerFullscreen')}
        </Button>
      )}
      {mode && (
        <div className="flex max-w-sm items-center gap-3 text-sm">
          <span className="shrink-0">{t('messages.playerDrumVolume')}</span>
          <Slider
            aria-label={t('messages.playerDrumVolume')}
            value={[drumVolume]}
            min={0}
            max={100}
            step={1}
            onValueChange={(value) => {
              const next = typeof value === 'number' ? value : value[0]
              drumVolumeRef.current = next
              setDrumVolume(next)
              sendDrumVolume(next)
            }}
          />
          <span className="w-9 shrink-0 text-right tabular-nums">{drumVolume}</span>
        </div>
      )}
      {status === 'finished' && (
        <p role="status" className="text-sm text-muted-foreground">
          {t('messages.playerFinished')}
        </p>
      )}
      {status === 'finished' && replay && replayResult && (
        <ReplaySummary replay={replay} result={replayResult} locale={locale} />
      )}
      {mode && playerUrl ? (
        <iframe
          onError={retryPlayerOrigin}
          key={attempt}
          ref={iframe}
          src={playerUrl}
          title={t('messages.chartPreview')}
          className="aspect-video w-full rounded-xl border bg-black"
          allow="autoplay; fullscreen"
          allowFullScreen
          onLoad={() => send('hello')}
        />
      ) : (
        <div className="flex min-h-40 items-center justify-center rounded-xl bg-muted/40 p-6 text-sm text-muted-foreground">
          {t('messages.playerChoose')}
        </div>
      )}
    </section>
  )
}

// A replay played to the end: the play as the player judged it again, and how early or late its
// hits were. A count that differs from the stored score means the recording was not shown as it
// was played (a chart or a player of another version).
function ReplaySummary({
  replay,
  result,
  locale,
}: {
  replay: ScoreReplay
  result: PlayerReplayResult
  locale: string
}) {
  const { t } = useTranslation()
  const stored = replay.score
  const differs =
    result.score !== stored.score ||
    result.good !== stored.good ||
    result.ok !== stored.ok ||
    result.bad !== stored.bad
  const ms = (value: number | null) =>
    value === null
      ? t('messages.replayNoTiming')
      : t('messages.replayMilliseconds', {
          value:
            (value > 0 ? '+' : '') + value.toLocaleString(locale, { maximumFractionDigits: 1 }),
        })
  // A spread has no sign.
  const deviation = (value: number | null) =>
    value === null
      ? t('messages.replayNoTiming')
      : t('messages.replayMilliseconds', {
          value: value.toLocaleString(locale, { maximumFractionDigits: 1 }),
        })
  const rows: [string, string][] = [
    [t('messages.score'), result.score.toLocaleString(locale)],
    [t('messages.good'), result.good.toLocaleString(locale)],
    [t('messages.ok'), result.ok.toLocaleString(locale)],
    [t('messages.bad'), result.bad.toLocaleString(locale)],
    [t('messages.drumroll'), result.drumroll.toLocaleString(locale)],
    [t('messages.replayMaxCombo'), result.maxCombo.toLocaleString(locale)],
    [t('messages.replayMeanOffset'), ms(result.meanMs)],
    [t('messages.replayDeviation'), deviation(result.deviationMs)],
    [t('messages.replayEarly'), result.early.toLocaleString(locale)],
    [t('messages.replayLate'), result.late.toLocaleString(locale)],
  ]
  return (
    <section
      className="space-y-3 rounded-xl border p-4 text-sm"
      aria-label={t('messages.replaySummary')}
      data-testid="replay-summary"
    >
      <h3 className="font-extrabold">{t('messages.replaySummary')}</h3>
      {differs && <p role="alert">{t('messages.replayDiffers')}</p>}
      <dl className="grid grid-cols-2 gap-x-6 gap-y-1 sm:grid-cols-5">
        {rows.map(([label, value]) => (
          <div key={label} className="flex flex-col">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="font-semibold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      <p className="text-muted-foreground">{t('messages.replayOffsetNote')}</p>
    </section>
  )
}
