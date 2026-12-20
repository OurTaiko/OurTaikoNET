import { describe, expect, it } from 'vitest'
import { stageRootsOf } from './chart-player-assets'

describe('where the chart player reads the stage from', () => {
  it('is the published stage folder of the root, once', () => {
    const root = 'https://distrib.ourtaiko.org/'
    expect(stageRootsOf({ baseUrl: root, canonicalBaseUrl: root })).toEqual([
      'https://distrib.ourtaiko.org/stage/otanim/',
    ])
  })

  it('has the canonical root behind a mirror', () => {
    expect(
      stageRootsOf({
        baseUrl: 'https://mirror.example/ourtaiko/',
        canonicalBaseUrl: 'https://distrib.ourtaiko.org/',
      }),
    ).toEqual([
      'https://mirror.example/ourtaiko/stage/otanim/',
      'https://distrib.ourtaiko.org/stage/otanim/',
    ])
  })
})
