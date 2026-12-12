import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { SongCover } from './song-cover'

const cover = (bpm?: number) => renderToStaticMarkup(createElement(SongCover, { bpm }))

describe('song cover tempo', () => {
  it.each([
    [85.00004577636719, '85'],
    [134.895, '134.895'],
    [179.99999, '180'],
    [120.50001, '120.5'],
    [123.45678, '123.457'],
  ])('shows %s with at most three decimal places', (bpm, label) => {
    expect(cover(bpm)).toContain(`>${label} BPM<`)
  })

  it('never rounds a positive tempo down to zero', () => {
    expect(cover(0.0001)).toContain('>&lt;0.001 BPM<')
  })

  it.each([undefined, 0, -1, NaN, Infinity])('omits an unknown tempo (%s)', (bpm) => {
    expect(cover(bpm)).not.toContain(' BPM')
  })
})
