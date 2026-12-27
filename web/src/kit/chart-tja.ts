// A chart's stored TJA, read for what shows or plays it: the chart image, the embedded player,
// a recorded play.
import { useEffect, useMemo, useState } from 'react'
import type { ChartBase } from './api/types'
import { i18n } from './i18n'
import { fetchWithFallback, fileUrls } from './distribution'
import { fetchChartFile, type ChartResource } from './resource-download'
import { maxTja } from './tja'
import { withChartTitles } from './tja-titles'

/**
 * The text of `chart`'s TJA: `source` as stored, `titled` naming the chart as the site does
 * (not as the stored headers may). Both are empty until it has come, or while `chart` is null;
 * `error` says why it did not, and `reload` reads it again. It is read anew when any block
 * changed (the file behind it did).
 *
 * `file` is read instead of the chart's own TJA: the one a recording was played on, which the
 * chart may no longer have. Null: which one is not known yet, and nothing is read.
 */
export function useChartTja(chart: ChartBase | null, file?: ChartResource | null) {
  const [source, setSource] = useState('')
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const id = file === null ? '' : (chart?.id ?? '')
  const path = file?.path ?? ''
  // A path names the file by its content; the chart's own changes with its blocks.
  const version = path || (chart?.difficulties.map((d) => d.chartHash ?? '').join(',') ?? '')
  const titled = useMemo(
    () => (source && chart ? withChartTitles(source, chart) : ''),
    [source, chart],
  )
  useEffect(() => {
    setSource('')
    setError('')
    if (!id) return
    const controller = new AbortController()
    async function load() {
      try {
        const init: RequestInit = { signal: controller.signal, credentials: 'omit' }
        const named = path ? await fileUrls(path) : null
        const response = named
          ? await fetchWithFallback(named.url, named.fallbackUrl, init)
          : await fetchChartFile(id, 'tja', init)
        if (!response.ok)
          throw new Error(i18n.t('messages.chartHttpError', { status: response.status }))
        if (Number(response.headers.get('Content-Length')) > maxTja)
          throw new Error(i18n.t('messages.chartExceedsThePreviewSizeLimit'))
        const bytes = await response.arrayBuffer()
        if (bytes.byteLength > maxTja)
          throw new Error(i18n.t('messages.chartExceedsThePreviewSizeLimit'))
        // Stored TJA files are always UTF-8.
        const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
        if (!controller.signal.aborted) setSource(text)
      } catch (e) {
        if (!controller.signal.aborted)
          setError(e instanceof Error ? e.message : i18n.t('messages.failedToLoadChart'))
      }
    }
    void load()
    return () => controller.abort()
  }, [id, path, version, attempt])
  return { source, titled, error, reload: () => setAttempt((n) => n + 1) }
}
