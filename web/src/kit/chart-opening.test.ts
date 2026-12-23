import { expect, it, vi } from 'vitest'
import type { Chart, Result } from 'otview'
import { openChart, type MadePlayer } from './chart-opening'

const single = { text: 'TJA', course: 'Oni', side: 'single', replay: '{}', files: {} } as Chart
const double = { ...single, second: { course: 'Hard', side: 'single', replay: '{}' } } as Chart
const [first, below] = [{ score: 1 } as Result, { score: 2 } as Result]

/** A player on the page; what it is given to open ends as the test says. */
function onPage(opened = '') {
  let end: { done: () => void; fail: (reason: unknown) => void }
  const opening = () =>
    new Promise<never>((resolve, reject) => {
      end = { done: resolve as () => void, fail: reject }
    })
  const player = {
    open: vi.fn(opening),
    replace: vi.fn(opening),
    pause: vi.fn(),
    seek: vi.fn(),
    setHandsSeat: vi.fn(),
    begin: -1,
    state: { exporting: false, result: first, second: { result: below } },
  }
  const controls = { setLoading: vi.fn(), setNote: vi.fn(), opened: vi.fn() }
  const made = { player, controls, opened, gone: false } as unknown as MadePlayer
  const on = { onOpened: vi.fn(), onSecondFailed: vi.fn(), onFailed: vi.fn() }
  const settled = () => new Promise((resolve) => setTimeout(resolve))
  return {
    ...{ made, player, controls, on },
    done: () => (end.done(), settled()),
    fail: (reason: unknown) => (end.fail(reason), settled()),
    said: () => Object.values(on).reduce((n, one) => n + one.mock.calls.length, 0),
  }
}

it('gives how the recordings were judged again, 1P first', async () => {
  const page = onPage()
  openChart(page.made, double, 'both', 2, page.on)
  expect(page.player.setHandsSeat).toHaveBeenCalledWith(2)
  await page.done()
  expect(page.on.onOpened).toHaveBeenCalledWith([first, below])
  expect(page.controls.opened).toHaveBeenCalledOnce()
  expect(page.made.opened).toBe('both')
})

it('keeps the rest of the chart for another course of it', async () => {
  const page = onPage('song')
  openChart(page.made, { ...single, replay: null }, 'song', 1, page.on)
  expect(page.player.open).not.toHaveBeenCalled()
  expect(page.player.replace).toHaveBeenCalledOnce()
  await page.done()
  expect(page.player.seek).toHaveBeenCalledWith(-1)
  // The chart playing itself has nothing judged.
  expect(page.on.onOpened).toHaveBeenCalledWith([])
})

it('asks for the one recording when the two cannot be shown together', async () => {
  const page = onPage()
  openChart(page.made, double, 'both', 1, page.on)
  await page.fail(new Error('REPLAY_VERSION'))
  expect(page.on.onSecondFailed).toHaveBeenCalledOnce()
  expect(page.said()).toBe(1)
  // Which is opened next, and says itself why it fails.
  openChart(page.made, single, 'one', 1, page.on)
  const reason = new Error('no network')
  await page.fail(reason)
  expect(page.on.onFailed).toHaveBeenCalledWith(reason)
  expect(page.said()).toBe(2)
  expect(page.controls.setLoading).toHaveBeenLastCalledWith(false)
})

it('says nothing of a chart whose player went while opening it', async () => {
  // The page's language changed: the player is destroyed before the effect that opened the chart
  // is cleaned up, and rejects.
  const page = onPage()
  openChart(page.made, double, 'both', 1, page.on)
  page.made.gone = true
  await page.fail(new DOMException('the player is gone', 'AbortError'))
  expect(page.said()).toBe(0)
  // Nor is anything opened in it.
  openChart(page.made, single, 'one', 1, page.on)
  expect(page.player.open).toHaveBeenCalledOnce()
})

it('says nothing of a chart that was given up for another', async () => {
  for (const end of ['done', 'fail'] as const) {
    const page = onPage()
    openChart(page.made, double, 'both', 1, page.on)()
    expect(page.player.pause).toHaveBeenCalledOnce()
    await page[end](new Error('late'))
    expect(page.said()).toBe(0)
  }
})
