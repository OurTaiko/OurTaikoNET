import { describe, expect, it } from 'vitest'
import { resolveDonLook, type DonCatalog, type DonCatalogItem, type DonLook } from './catalog'

const item = (id: number, path: string): DonCatalogItem => ({
  id,
  name: {},
  file: { path, size: 1, sha256: '0' },
})

const file = { path: 'base', size: 1, sha256: '0' }
const catalog: DonCatalog = {
  version: 1,
  base: { animations: file, face: file, faceAnimations: file },
  defaultColors: { p1: ['#111111', '#222222', '#333333'], p2: ['#222222', '#111111', '#333333'] },
  items: {
    cos: [item(0, 'cos/0.glb'), item(30, 'cos/30.glb')],
    head: [item(0, 'head/0.glb'), item(3, 'head/3.glb')],
    body: [item(0, 'body/0.glb'), item(4, 'body/4.glb')],
    puchi: [],
    background: [item(1, 'background/1.glb')],
  },
}

const look = (more: Partial<DonLook>): DonLook => ({
  costume: true,
  cos: 30,
  head: 3,
  body: 4,
  puchi: 0,
  colors: null,
  ...more,
})

describe('resolveDonLook', () => {
  it('draws a background before the outfit, with a costume or a head and a body', () => {
    expect(resolveDonLook(catalog, look({ background: 1 })).parts.map((p) => p.kind)).toEqual([
      'background',
      'cos',
    ])
    const mixed = resolveDonLook(catalog, look({ costume: false, background: 1 })).parts
    expect(mixed.map((p) => [p.kind, p.item.id, p.normalizeFace])).toEqual([
      ['background', 1, false],
      ['body', 4, false],
      ['head', 3, true],
    ])
  })

  it('has no background for 0, for a look from before backgrounds, or for one not in the catalog', () => {
    for (const background of [0, undefined, 9])
      expect(resolveDonLook(catalog, look({ background })).parts.map((p) => p.kind)).toEqual([
        'cos',
      ])
    // a catalog written before backgrounds has no list of them
    const old = { ...catalog, items: { ...catalog.items, background: undefined } }
    expect(resolveDonLook(old, look({ background: 1 })).parts.map((p) => p.kind)).toEqual(['cos'])
  })
})
