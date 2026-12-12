import { describe, expect, it } from 'vitest'
import { twinPath } from './twin'

describe('the page the source switch goes to', () => {
  it.each(['/', '/playlists', '/dans', '/dans/new', '/me/playlists', '/me/profile', '/login'])(
    'keeps %s, which both sources have',
    (path) => {
      expect(twinPath(path, false)).toBe(path)
    },
  )
  it('reads an address with a trailing slash as the same page', () => {
    expect(twinPath('/playlists/', false)).toBe('/playlists')
  })
  it('keeps the chart manager for a player who may upload there', () => {
    expect(twinPath('/me/charts', true)).toBe('/me/charts')
    expect(twinPath('/me/charts/publish', true)).toBe('/me/charts/publish')
    expect(twinPath('/upload', true)).toBe('/upload')
  })
  it('goes to the songs when the player may not upload there', () => {
    expect(twinPath('/me/charts', false)).toBe('/')
    expect(twinPath('/me/charts/publish', false)).toBe('/')
  })
  it.each([
    ['/playlists/0123456789abcdef0123456789abcdef', '/playlists'],
    ['/dans/0123456789abcdef0123456789abcdef', '/dans'],
    ['/dans/0123456789abcdef0123456789abcdef/edit', '/dans'],
    ['/charts/0123456789abcdef0123456789abcdef', '/'],
    ['/charts/0123456789abcdef0123456789abcdef/update', '/'],
    ['/charts/0123456789abcdef0123456789abcdef/comments/abc', '/'],
  ])("goes from %s, which is one source's own, to %s", (from, to) => {
    expect(twinPath(from, true)).toBe(to)
  })
  it('goes to the songs from an address it does not know', () => {
    expect(twinPath('/somewhere/else', true)).toBe('/')
  })
})

describe('switching sources during a chart search', () => {
  it('keeps the submitted song name, not the old result page', () => {
    const q = '吸哈2000 & A+B #1'
    const query = new URLSearchParams({ q, page: '5' })
    expect(twinPath('/', false, '?' + query)).toBe('/?' + new URLSearchParams({ q }))
  })

  it('keeps shared filters and drops source-specific filters and unrelated parameters', () => {
    const shared = 'q=2000&course=Oni&level=10&category=game&tag=abc&order=hot'
    expect(twinPath('/', true, '?' + shared + '&event=abc&files=yes&nijiiro=1&returnTo=/')).toBe(
      '/?' + shared,
    )
  })

  it.each(['namco', 'rhythm-game'])(
    'drops the exclusive category %s and invalid filters',
    (category) => {
      expect(twinPath('/', false, '?category=' + category + '&order=bpm&course=bad&level=11')).toBe(
        '/',
      )
    },
  )

  it.each([
    ['/charts/abc', '/'],
    ['/me/charts', '/me/charts'],
    ['/playlists', '/playlists'],
    ['/dans', '/dans'],
  ])('does not leak %s parameters to discovery', (path, target) => {
    expect(twinPath(path, true, '?q=abc&level=5')).toBe(target)
  })
  it('keeps an owner-scoped search out of public search', () => {
    expect(twinPath('/', true, '?owner=id&q=private')).toBe('/')
  })
})
