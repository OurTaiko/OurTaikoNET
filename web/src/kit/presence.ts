// Telling the site that the signed-in player is here, and at what: the website's part of the
// players' presence (the server's internal/presence; the game reports its own).
//
// A tab is a session of the player, under a name made up when the page loads. While somebody is
// signed in and the page is shown, it reports what the page is (one of three things, never the
// address) as often as the server's answer asks, and again when the page becomes another kind.
// A hidden tab reports nothing: the server takes a session that stays silent for away. A tab
// that is closed says so, so that the player is not shown online for as long as that takes.
import { useEffect } from 'react'
import { ApiError, api, jsonRequest } from './api/client'
import { SITE_API_ROOT } from './api/config'
import { currentSession, useAccount } from './session'
import type { SourceId } from './source'

/** What a page of the site is, as far as anyone is told. */
export type WebActivity = 'browsing' | 'viewing_chart' | 'editing'
export type Place = { activity: WebActivity; source?: SourceId; chartId?: string }

const chartId = /^[0-9a-f]{32}$/

/**
 * What the page at `path` of `area` is: a chart's own page (with the chart, where the address
 * names it by its ID and not by its number), the chart editor, or any other page.
 */
export function placeOf(area: SourceId | '', path: string): Place {
  const parts = path.split('/').filter(Boolean)
  if (area === '') return { activity: parts[0] === 'edit' ? 'editing' : 'browsing' }
  // /charts/{id} and a comment under it (/charts/{id}/comments/{comment}); the pages that
  // change a chart (…/edit, …/update) are not looking at it.
  const page =
    parts[0] === 'charts' && parts.length >= 2 && (parts.length === 2 || parts[2] === 'comments')
  if (!page) return { activity: 'browsing' }
  return chartId.test(parts[1])
    ? { activity: 'viewing_chart', source: area, chartId: parts[1] }
    : { activity: 'viewing_chart' }
}

const samePlace = (a: Place, b: Place) =>
  a.activity === b.activity && a.source === b.source && a.chartId === b.chartId

/** A name for this tab's session: 32 hex digits nobody could guess. */
export function sessionName(
  random: (bytes: Uint8Array) => void = (b) => crypto.getRandomValues(b),
) {
  const bytes = new Uint8Array(16)
  random(bytes)
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('')
}

/** The answer to a report, as far as the website reads it: it shows no news of friends. */
export type Reported = { interval?: number }

/** What a Reporter is given to reach the server and to know whether the page is shown. */
export type Wire = {
  /** Reports the place; rejects with an ApiError the server answered. */
  report: (place: Place) => Promise<Reported>
  /** Says the session is over; nothing waits for the answer. */
  leave: () => void
  visible: () => boolean
}

/** How long a report stands when the server's answer does not say, in seconds. */
export const defaultInterval = 30
/** The least time between two reports of a session, in milliseconds: the server takes no more. */
export const leastGap = 5000

/**
 * Decides when a tab reports. It reports while somebody is signed in and the page is shown:
 * at once when either becomes true, again after the interval the server asked for, and sooner
 * when the place changes, though never within leastGap of the report before. A server that
 * has no such route (an older one) is not asked again; one that says nobody is signed in is
 * not asked until somebody else is; one that says too many is asked again when it says.
 */
export class Reporter {
  private user: string | null = null
  private place: Place = { activity: 'browsing' }
  private timer: ReturnType<typeof setTimeout> | undefined
  private last = -Infinity
  private sending = false
  private again = false
  private reported = false
  /** No route for it on this server. */
  private unsupported = false
  /** The server said this user is not signed in. */
  private refused: string | null = null

  constructor(private readonly wire: Wire) {}

  /** Who is signed in on the page, and what the page is. */
  set(user: string | null, place: Place) {
    const moved = !samePlace(place, this.place)
    const changed = user !== this.user
    this.user = user
    this.place = place
    if (changed) {
      // Whoever was here has signed out, and with that lost the right to say they left: their
      // session runs out by itself.
      this.reported = false
      this.refused = null
    }
    if (changed || moved) this.soon()
  }

  /** The page was shown again, or hidden. */
  shown() {
    if (this.wire.visible()) this.soon()
    else this.stop()
  }

  /** The page is going away: the session ends now rather than when its time runs out. */
  end() {
    this.stop()
    if (!this.reported) return
    this.reported = false
    this.wire.leave()
  }

  private get running() {
    return !!this.user && !this.unsupported && this.refused !== this.user && this.wire.visible()
  }

  private stop() {
    clearTimeout(this.timer)
    this.timer = undefined
  }

  /** Reports as soon as the gap since the report before allows. */
  private soon() {
    this.stop()
    if (!this.running) return
    this.wait(Math.max(0, this.last + leastGap - Date.now()))
  }

  private wait(ms: number) {
    this.stop()
    this.timer = setTimeout(() => void this.send(), ms)
  }

  private async send() {
    this.timer = undefined
    if (!this.running) return
    if (this.sending) {
      // The place changed while a report was on its way: one more follows it.
      this.again = true
      return
    }
    this.sending = true
    const user = this.user
    this.last = Date.now()
    let next = defaultInterval * 1000
    try {
      const answer = await this.wire.report(this.place)
      if (this.user === user) this.reported = true
      if (answer.interval && answer.interval > 0) next = answer.interval * 1000
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) this.unsupported = true
      else if (e instanceof ApiError && e.status === 401) this.refused = user
      else if (e instanceof ApiError && e.retryAfter > 0) next = e.retryAfter * 1000
      // Anything else (offline, a server restarting) is tried again in its turn.
    } finally {
      this.sending = false
    }
    if (!this.running) return
    if (this.again) {
      this.again = false
      this.soon()
    } else if (!this.timer) this.wait(Math.max(next, leastGap))
  }
}

const address = `${SITE_API_ROOT}/me/presence`

let reporter: Reporter | null = null
/** This page's reporter, made and wired to the browser the first time it is needed. */
function pageReporter() {
  if (reporter) return reporter
  const session = sessionName()
  const csrf = () => currentSession().session.csrfToken
  const mine = new Reporter({
    report: (place) => api<Reported>(address, jsonRequest('PUT', { session, ...place }, csrf())),
    // keepalive: the request outlives the page that made it.
    leave: () =>
      void fetch(`${address}?session=${session}`, {
        method: 'DELETE',
        headers: { 'X-CSRF-Token': csrf() },
        credentials: 'include',
        keepalive: true,
      }).catch(() => {}),
    visible: () => document.visibilityState === 'visible',
  })
  document.addEventListener('visibilitychange', () => mine.shown())
  window.addEventListener('pagehide', () => mine.end())
  // A page taken back out of the browser's cache is shown without having been loaded again.
  window.addEventListener('pageshow', (event) => {
    if (event.persisted) mine.shown()
  })
  reporter = mine
  return mine
}

/** In the site's frame: reports the page shown for as long as somebody is signed in. */
export function usePresenceReport(area: SourceId | '', path: string) {
  const user = useAccount()?.id ?? null
  useEffect(() => {
    // Nothing is set up for a visitor who never signs in.
    if (!user && !reporter) return
    pageReporter().set(user, placeOf(area, path))
  }, [user, area, path])
}
