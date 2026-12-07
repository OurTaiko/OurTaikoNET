import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { i18n, t } from '../i18n'
import { uploadChart } from './client'
import { endpoints } from './endpoints'

// A stand-in for XMLHttpRequest that keeps every request sent, for the test to answer.
class FakeXHR {
  static sent: FakeXHR[] = []
  method = ''
  url = ''
  headers: Record<string, string> = {}
  body: FormData | undefined
  status = 0
  responseText = ''
  withCredentials = false
  upload: {
    onprogress: ((e: { loaded: number }) => void) | null
    onload: (() => void) | null
  } = { onprogress: null, onload: null }
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  onabort: (() => void) | null = null
  onloadend: (() => void) | null = null
  open(method: string, url: string) {
    this.method = method
    this.url = url
  }
  setRequestHeader(name: string, value: string) {
    this.headers[name] = value
  }
  send(body: FormData) {
    this.body = body
    FakeXHR.sent.push(this)
  }
  abort() {
    this.onabort?.()
    this.onloadend?.()
  }
  progress(loaded: number) {
    this.upload.onprogress?.({ loaded })
  }
  respond(status: number, data: unknown) {
    this.upload.onload?.()
    this.status = status
    this.responseText = JSON.stringify(data)
    this.onload?.()
    this.onloadend?.()
  }
}

const staged = () => FakeXHR.sent.filter((x) => x.url === endpoints.uploads)
const submissions = () => FakeXHR.sent.filter((x) => x.url === endpoints.charts)

beforeEach(async () => {
  FakeXHR.sent = []
  vi.stubGlobal('XMLHttpRequest', FakeXHR)
  await i18n.changeLanguage('en')
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

function chartForm() {
  const form = new FormData()
  form.append('tja', new File(['TITLE:A'], 'a.tja'))
  form.append('audio', new File(['x'.repeat(100)], 'a.ogg'))
  form.append('movie', new File(['y'.repeat(300)], 'a.mp4'))
  form.append('description', 'hello')
  return form
}

it('stages every file side by side, then submits them by ID with the other fields', async () => {
  const progress: number[] = []
  const done = uploadChart(chartForm(), 'csrf', 'key-1', new AbortController().signal, (n) =>
    progress.push(n),
  )
  // All three are under way before any has finished.
  await vi.waitFor(() => expect(staged()).toHaveLength(3))
  expect(staged().map((x) => [...x.body!.keys()])).toEqual([['tja'], ['audio'], ['movie']])
  expect(staged().every((x) => x.headers['X-CSRF-Token'] === 'csrf')).toBe(true)
  staged()[2].progress(150)
  expect(progress.at(-1)).toBe(Math.round((150 / 407) * 100))
  staged().forEach((x, i) => x.respond(201, { id: `id-${i}` }))
  await vi.waitFor(() => expect(submissions()).toHaveLength(1))
  const submission = submissions()[0]
  expect(submission.headers).toMatchObject({
    'Idempotency-Key': 'key-1',
    Prefer: 'respond-async',
  })
  expect(submission.body!.get('description')).toBe('hello')
  expect(submission.body!.get('tja')).toBeNull()
  expect(JSON.parse(submission.body!.get('stagedFiles') as string)).toEqual({
    tja: 'id-0',
    audio: 'id-1',
    movie: 'id-2',
  })
  submission.respond(202, { status: 'processing' })
  await expect(done).resolves.toEqual({ status: 'processing' })
  expect(progress.at(-1)).toBe(100)
})

it('sends a submission again without the files it staged, and stages anew once they are gone', async () => {
  const form = chartForm()
  const signal = new AbortController().signal
  const first = uploadChart(form, 'csrf', 'key-2', signal, () => {})
  await vi.waitFor(() => expect(staged()).toHaveLength(3))
  staged().forEach((x, i) => x.respond(201, { id: `id-${i}` }))
  await vi.waitFor(() => expect(submissions()).toHaveLength(1))
  submissions()[0].respond(503, { code: 'UPLOAD_BUSY' })
  await expect(first).rejects.toMatchObject({ cause: { code: 'UPLOAD_BUSY' } })

  // The busy server's retry names the same files without sending them.
  const second = uploadChart(form, 'csrf', 'key-2', signal, () => {})
  await vi.waitFor(() => expect(submissions()).toHaveLength(2))
  expect(staged()).toHaveLength(3)
  // They have expired meanwhile: staged once more, then submitted.
  submissions()[1].respond(409, { code: 'STAGED_FILE_MISSING' })
  await vi.waitFor(() => expect(staged()).toHaveLength(6))
  staged()
    .slice(3)
    .forEach((x, i) => x.respond(201, { id: `new-${i}` }))
  await vi.waitFor(() => expect(submissions()).toHaveLength(3))
  expect(JSON.parse(submissions()[2].body!.get('stagedFiles') as string)).toEqual({
    tja: 'new-0',
    audio: 'new-1',
    movie: 'new-2',
  })
  submissions()[2].respond(201, { id: 'chart' })
  await expect(second).resolves.toEqual({ id: 'chart' })
})

it('gives a file up when it stops moving, not after a fixed time, and stops the others', async () => {
  vi.useFakeTimers()
  const done = uploadChart(chartForm(), 'csrf', 'key-3', new AbortController().signal, () => {})
  done.catch(() => {})
  await vi.waitFor(() => expect(staged()).toHaveLength(3))
  const [tja, audio, movie] = staged()
  tja.respond(201, { id: 'tja' })
  audio.respond(201, { id: 'audio' })
  const aborted = vi.spyOn(movie, 'abort')
  // Five minutes in all, but never a minute without progress.
  for (let i = 1; i <= 10; i++) {
    vi.advanceTimersByTime(30_000)
    movie.progress(i)
  }
  expect(aborted).not.toHaveBeenCalled()
  vi.advanceTimersByTime(60_000)
  expect(aborted).toHaveBeenCalled()
  await expect(done).rejects.toThrow(t('messages.requestTimedOutPleaseRetryLater'))
  expect(submissions()).toHaveLength(0)
})
