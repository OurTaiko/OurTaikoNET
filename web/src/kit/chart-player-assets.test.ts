import { describe, expect, it } from 'vitest'
import { distributionRootsOf } from './chart-player-assets'

describe('where the chart player reads the stage from', () => {
  it('passes the distribution root once when both roots match', () => {
    const root = 'https://distrib.ourtaiko.org/'
    expect(distributionRootsOf({ baseUrl: root, canonicalBaseUrl: root })).toEqual([
      'https://distrib.ourtaiko.org/',
    ])
  })

  it('has the canonical root behind a mirror', () => {
    expect(
      distributionRootsOf({
        baseUrl: 'https://mirror.example/ourtaiko/',
        canonicalBaseUrl: 'https://distrib.ourtaiko.org/',
      }),
    ).toEqual(['https://mirror.example/ourtaiko/', 'https://distrib.ourtaiko.org/'])
  })
})
