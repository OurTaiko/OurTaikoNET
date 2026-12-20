import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CornersOutIcon } from '@phosphor-icons/react'
import { Button } from './components/ui/button'
import { Slider } from './components/ui/slider'
import type { ChartBase } from './api/types'
import { canonicalPlayerUrl, resolvePlayerUrl } from './embedded-player-source'
import { askSource } from './distribution'
import { PlayerAudioLoad, type PlayerFiles } from './embedded-player-audio'
import { pathResource, readChartResources } from './resource-download'
import {
  defaultDrumVolume,
  isPlayerMessage,
  playerChannel,
  playerDrumVolume,
  type PlayerMode,
} from './embedded-player-protocol'

// The Unity player (OurTaikoView_Web), in an iframe: the one a visitor plays the chart on. It is
// here for practice only; the chart playing itself and a recorded play are shown by the lighter
// player in chart-player.tsx.
const mode: PlayerMode = 'practice'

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
  onClose,
}: {
  chart: ChartBase
  source: string
  course: string
  // The visitor closed the player, here or inside it.
  onClose: () => void
}) {
  const { t } = useTranslation()
  const chartId = chart.id
  const audioType = chart.audioName.split('.').pop()?.toLowerCase() || 'ogg'
  const hasMovie = Boolean(chart.movieHash)
  const iframe = useRef<HTMLIFrameElement>(null)
  const request = useRef('')
  const audioLoad = useRef<PlayerAudioLoad | null>(null)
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
  useEffect(() => {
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
  }, [attempt])
  const retryPlayerOrigin = useCallback(() => {
    if (!playerUrl) return false
    const canonical = canonicalPlayerUrl(playerUrl)
    if (canonical === playerUrl) return false
    setPlayerUrl(canonical)
    setReady(false)
    return true
  }, [playerUrl])
  useEffect(() => {
    if (!playerUrl || ready || canonicalPlayerUrl(playerUrl) === playerUrl) return
    // Only a mirror that never starts the player (a missing object shows OSS's own page) is
    // left for the origin; a slow mainland download of the ~40 MB build is not.
    const timeout = window.setTimeout(retryPlayerOrigin, 90_000)
    return () => window.clearTimeout(timeout)
  }, [playerUrl, ready, retryPlayerOrigin])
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
        onClose()
      } else if (['loading', 'loaded', 'finished'].includes(data.type)) {
        setStatus(data.type)
      }
    }
    window.addEventListener('message', receive)
    return () => window.removeEventListener('message', receive)
  }, [playerOrigin, sendDrumVolume, ready, retryPlayerOrigin, onClose])

  useEffect(() => {
    if (!ready || !source) return
    const load = new PlayerAudioLoad({
      files: (signal) => playerFiles(chartId, hasMovie, signal),
      chartText: source,
      course,
      mode,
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
  }, [ready, source, chartId, course, playerOrigin, audioType, hasMovie])

  useEffect(() => {
    if (ready || error) return
    const timeout = window.setTimeout(() => {
      setError('PLAYER_BOOT_TIMEOUT')
      setStatus('error')
    }, 120_000)
    return () => window.clearTimeout(timeout)
  }, [ready, error, attempt])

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
        <Button
          variant="ghost"
          onClick={() => {
            audioLoad.current?.dispose()
            send('unload')
            onClose()
          }}
        >
          {t('messages.playerClose')}
        </Button>
      </div>
      <p className="text-sm text-muted-foreground">
        {touch ? t('messages.playerHelpTouch') : t('messages.playerHelp')}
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
      {document.fullscreenEnabled && (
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
      {status === 'finished' && (
        <p role="status" className="text-sm text-muted-foreground">
          {t('messages.playerFinished')}
        </p>
      )}
      {playerUrl ? (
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
          {t('messages.loadingChartPreview')}
        </div>
      )}
    </section>
  )
}
