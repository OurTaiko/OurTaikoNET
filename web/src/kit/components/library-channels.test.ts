import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it } from 'vitest'
import { i18n } from '../i18n'
import { setArea } from '../source'
import { LibraryChannels, channelOf } from './library-channels'

afterEach(() => setArea('fanmade'))

const none = { order: '', recent: '', newcomer: '', following: '' }

it('names the channel the filters are, and none when they are something else', () => {
  expect(channelOf(none)).toBe('all')
  expect(channelOf({ ...none, order: 'top', recent: 'week' })).toBe('weekTop')
  expect(channelOf({ ...none, order: 'top' })).toBe('top')
  expect(channelOf({ ...none, newcomer: 'yes' })).toBe('newMakers')
  expect(channelOf({ ...none, following: 'yes' })).toBe('following')
  expect(channelOf({ ...none, order: 'hot' })).toBeUndefined()
  expect(channelOf({ ...none, newcomer: 'yes', following: 'yes' })).toBeUndefined()
})

const bar = (source: 'fanmade' | 'official', signedIn: boolean, filters = none) => {
  setArea(source)
  return renderToStaticMarkup(h(LibraryChannels, { filters, signedIn, onChange: () => {} }))
}

it('offers new makers only where there are makers, and follows only to someone signed in', () => {
  const makers = i18n.t('discovery.channels.newMakers')
  const following = i18n.t('discovery.channels.following')
  expect(bar('fanmade', true)).toContain(makers)
  expect(bar('official', true)).not.toContain(makers)
  expect(bar('fanmade', true)).toContain(following)
  expect(bar('fanmade', false)).not.toContain(following)
})

it('marks the channel in use', () => {
  const html = bar('fanmade', false, { ...none, order: 'top' })
  expect(html.match(/aria-current="page"/g)).toHaveLength(1)
  expect(html).toContain(`aria-current="page"`)
  expect(bar('fanmade', false, { ...none, order: 'hot' })).not.toContain('aria-current')
})
