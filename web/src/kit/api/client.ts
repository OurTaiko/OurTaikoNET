import { apiErrorMessage } from './error-message'
import { t } from '../i18n'
import { endpoints } from './endpoints'
import type { ChartBase } from './types'
import type { ReplacementPreview } from '../replacement-diff'
import { ApiError, createApi, jsonRequest } from './request'

export { ApiError, jsonRequest }

export const api = createApi(apiErrorMessage, (status) => ({
  code: status === 413 ? 'FILE_TOO_LARGE' : 'SERVICE_UNAVAILABLE',
  message:
    status === 413
      ? t('messages.fileExceedsTheUploadSizeLimit')
      : t('messages.unexpectedServerResponsePleaseTryAgainLater'),
}))

/**
 * Sets a chart's background movie apart from its other files, with `offset` as its
 * MOVIEOFFSET when given. The server transcodes it after replying 202; the outcome arrives as
 * an upload_result notification.
 */
export function replaceMovie(
  chartId: string,
  file: File,
  offset: number | undefined,
  csrf: string,
  signal?: AbortSignal,
) {
  const form = new FormData()
  if (offset !== undefined) form.append('movieOffset', String(offset))
  form.append('movie', file)
  return api<{ status: 'processing' }>(endpoints.chartMovie(chartId), {
    method: 'PUT',
    headers: { 'X-CSRF-Token': csrf, Prefer: 'respond-async' },
    body: form,
    signal,
  })
}
/** Reads a new UTF-8 TJA for a chart as its replacement would, storing nothing. audioName is new audio's. */
export function previewReplacement(
  chartId: string,
  tja: File,
  audioName: string | undefined,
  csrf: string,
  signal: AbortSignal,
) {
  const form = new FormData()
  form.append('tja', tja)
  if (audioName) form.append('audioName', audioName)
  return api<ReplacementPreview>(endpoints.chartFilesPreview(chartId), {
    method: 'POST',
    headers: { 'X-CSRF-Token': csrf },
    body: form,
    signal,
  })
}
/** The files a chart submission carries; uploadChart stages each of them first. */
const uploadFileFields = new Set(['tja', 'audio', 'cover', 'bgimage', 'movie', 'lyrics'])

// Files already staged, by file and field: a submission sent again (after a busy server, or
// with a corrected TJA) names them instead of sending them again. The server keeps a staged
// file two hours and gives it up once a submission takes it.
const stagedIds = new WeakMap<File, Map<string, string>>()

/** How long an upload may send nothing, and how long its answer may take once all is sent. */
const UPLOAD_IDLE_MS = 60_000
const UPLOAD_ANSWER_MS = 240_000

/**
 * Sends a form and resolves with the JSON answer. Instead of one deadline for the whole
 * request, which a large file on a slow line cannot meet, it gives up when the body stops
 * moving for UPLOAD_IDLE_MS, or when the answer takes UPLOAD_ANSWER_MS after the last byte.
 * onProgress gets the bytes sent so far.
 */
function sendForm(
  method: string,
  url: string,
  form: FormData,
  headers: Record<string, string>,
  signal: AbortSignal,
  onProgress?: (loaded: number) => void,
): Promise<unknown> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open(method, url)
    xhr.withCredentials = true
    for (const [name, value] of Object.entries(headers)) xhr.setRequestHeader(name, value)
    let timer: ReturnType<typeof setTimeout> | undefined
    let timedOut = false
    const giveUpAfter = (ms: number) => {
      clearTimeout(timer)
      timer = setTimeout(() => {
        timedOut = true
        xhr.abort()
      }, ms)
    }
    xhr.upload.onprogress = (e) => {
      giveUpAfter(UPLOAD_IDLE_MS)
      onProgress?.(e.loaded)
    }
    xhr.upload.onload = () => giveUpAfter(UPLOAD_ANSWER_MS)
    xhr.onload = () => {
      try {
        const data = JSON.parse(xhr.responseText)
        if (xhr.status >= 200 && xhr.status < 300) resolve(data)
        else reject(new Error(apiErrorMessage(data), { cause: data }))
      } catch {
        reject(
          new Error(
            xhr.status === 413
              ? t('messages.fileExceedsTheUploadSizeLimit')
              : t('messages.unexpectedServerResponsePleaseRetry'),
          ),
        )
      }
    }
    xhr.onerror = () =>
      reject(new Error(t('messages.connectionLostRetryTheSameRequestWillNotSaveDuplicates')))
    xhr.onabort = () =>
      reject(
        new Error(
          timedOut
            ? t('messages.requestTimedOutPleaseRetryLater')
            : t('messages.waitingCancelledIfSavedAlreadyRetryingReturnsTheSavedChart'),
        ),
      )
    const abort = () => xhr.abort()
    signal.addEventListener('abort', abort, { once: true })
    xhr.onloadend = () => {
      clearTimeout(timer)
      signal.removeEventListener('abort', abort)
    }
    if (signal.aborted) {
      reject(new Error(t('messages.uploadCancelled')))
      return
    }
    giveUpAfter(UPLOAD_IDLE_MS)
    xhr.send(form)
  })
}

/**
 * Stages the given files side by side (POST /api/uploads), skipping those already staged,
 * and resolves with their IDs by field. onProgress gets the percentage of all their bytes
 * sent. When one fails the others are stopped.
 */
async function stageFiles(
  files: [string, File][],
  csrf: string,
  signal: AbortSignal,
  onProgress: (n: number) => void,
): Promise<Record<string, string>> {
  const sent = files.map(([field, file]) => (stagedIds.get(file)?.has(field) ? file.size : 0))
  const total = files.reduce((n, [, file]) => n + file.size, 0)
  const report = () =>
    onProgress(total ? Math.round((sent.reduce((a, b) => a + b, 0) / total) * 100) : 100)
  report()
  const each = new AbortController()
  const stop = () => each.abort()
  signal.addEventListener('abort', stop, { once: true })
  try {
    const ids = await Promise.all(
      files.map(async ([field, file], i) => {
        const known = stagedIds.get(file)?.get(field)
        if (known) return [field, known] as const
        const form = new FormData()
        form.append(field, file)
        try {
          const staged = (await sendForm(
            'POST',
            endpoints.uploads,
            form,
            { 'X-CSRF-Token': csrf },
            each.signal,
            (loaded) => {
              // The multipart framing is counted too; it is not the file's.
              sent[i] = Math.min(loaded, file.size)
              report()
            },
          )) as { id: string }
          const byField = stagedIds.get(file) ?? new Map<string, string>()
          byField.set(field, staged.id)
          stagedIds.set(file, byField)
          sent[i] = file.size
          report()
          return [field, staged.id] as const
        } catch (e) {
          each.abort()
          throw e
        }
      }),
    )
    return Object.fromEntries(ids)
  } finally {
    signal.removeEventListener('abort', stop)
  }
}

const forgetStaged = (files: [string, File][]) => {
  for (const [field, file] of files) stagedIds.get(file)?.delete(field)
}

/**
 * Publishes a chart, or replaces the files of replaceChartId. The files in form are first
 * staged side by side, each in a request of its own, so a slow line is not held to one
 * request's time for all of them; the submission then names them (stagedFiles) with the
 * other fields. onProgress gets the percentage of the files' bytes sent. Without
 * waitForResult the server answers once it has accepted the files, and the outcome arrives as
 * a notification, so the uploader need not stay on the page.
 */
export async function uploadChart<C extends ChartBase>(
  form: FormData,
  csrf: string,
  key: string,
  signal: AbortSignal,
  onProgress: (n: number) => void,
  replaceChartId?: string,
  waitForResult = false,
): Promise<C | { status: 'processing' }> {
  const files: [string, File][] = []
  const fields: [string, FormDataEntryValue][] = []
  for (const [name, value] of form.entries()) {
    if (uploadFileFields.has(name) && value instanceof File) files.push([name, value])
    else fields.push([name, value])
  }
  const headers: Record<string, string> = { 'X-CSRF-Token': csrf, 'Idempotency-Key': key }
  // RFC 7240: the client asks not to wait for processing.
  if (!waitForResult) headers.Prefer = 'respond-async'
  for (let attempt = 0; ; attempt++) {
    const ids = await stageFiles(files, csrf, signal, onProgress)
    const submission = new FormData()
    for (const [name, value] of fields) submission.append(name, value)
    submission.append('stagedFiles', JSON.stringify(ids))
    try {
      const result = (await sendForm(
        replaceChartId ? 'PUT' : 'POST',
        replaceChartId ? endpoints.chartFiles(replaceChartId) : endpoints.charts,
        submission,
        headers,
        signal,
      )) as C | { status: 'processing' }
      forgetStaged(files)
      return result
    } catch (e) {
      // A staged file expired or was used up (an earlier send of this very submission was
      // taken): stage the files again, once.
      const code = ((e as Error).cause as { code?: string } | undefined)?.code
      if (code === 'STAGED_FILE_MISSING' && attempt === 0) {
        forgetStaged(files)
        continue
      }
      throw e
    }
  }
}
