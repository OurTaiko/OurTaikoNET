import { describe, expect, it } from 'vitest'
import {
  headerFile,
  scanFolder,
  songHeaders,
  validateImages,
  validateLyrics,
} from './folder-upload'
import type { FolderFile } from './folder-upload'

const file = (path: string, content: BlobPart = 'x'): FolderFile => ({
  file: new File([content], path.split('/').pop()!),
  path,
})
const tja = (headers: string) =>
  `TITLE:Song\nBPM:120\n${headers}COURSE:Oni\nLEVEL:5\n#START\n1000,\n#END\n`

describe('song headers', () => {
  it('reads headers before #START in any case, the last declaration winning', () => {
    const headers = songHeaders(
      'title:A\r\nPREIMAGE:a.png\r\npreimage:b.png // art\r\n#START\r\nWAVE:late.ogg\r\n',
    )
    expect(headers).toEqual({ TITLE: 'A', PREIMAGE: 'b.png' })
  })
  it('takes the file name of a header path', () => {
    expect(headerFile('img\\jacket.png')).toBe('jacket.png')
    expect(headerFile('"../art/c.webp"')).toBe('c.webp')
    expect(headerFile('')).toBe('')
  })
})

describe('scanning a folder', () => {
  it('matches each TJA with the files its own folder names', async () => {
    const charts = await scanFolder([
      file(
        'pack/A/a.tja',
        tja('WAVE:Song A.ogg\nPREIMAGE:img\\Jacket.PNG\nBGIMAGE:../A/bg.jpg\nBGMOVIE:a.mp4\n'),
      ),
      file('pack/A/BG.JPG'),
      file('pack/A/song a.OGG'),
      file('pack/A/img/jacket.png'),
      file('pack/A/a.mp4'),
      file('pack/A/other.mp4'),
      file('pack/B/b.tja', tja('WAVE:b.mp3\n')),
      file('pack/B/b.mp3'),
      file('pack/B/cover.jpg'),
      file('pack/B/notes.txt'),
    ])
    expect(charts.map((c) => c.path)).toEqual(['pack/A/a.tja', 'pack/B/b.tja'])
    const [a, b] = charts
    // Matched files take the names their headers give, which the upload checks exactly.
    expect([a.audio?.name, a.cover?.name, a.background?.name, a.movie?.name]).toEqual([
      'Song A.ogg',
      'Jacket.PNG',
      'bg.jpg',
      'a.mp4',
    ])
    expect(a.missing).toEqual([])
    // A chart takes no image its headers do not name.
    expect([b.audio?.name, b.cover, b.background, b.movie]).toEqual(['b.mp3', null, null, null])
  })

  it('reports headers whose file is missing and keeps a lone file to show the mismatch', async () => {
    const [chart] = await scanFolder([
      file('x.tja', tja('WAVE:x.ogg\nPREIMAGE:x.png\nBGIMAGE:bg.png\n')),
      file('other.ogg'),
      file('bg.png'),
    ])
    expect(chart.audio?.name).toBe('other.ogg')
    // A declared PREIMAGE is not replaced by another image, nor by BGIMAGE's.
    expect(chart.cover).toBeNull()
    expect(chart.missing).toEqual([
      { header: 'WAVE', value: 'x.ogg' },
      { header: 'PREIMAGE', value: 'x.png' },
    ])
  })

  it('checks chosen images against their headers', async () => {
    const prepared = {
      file: new File([tja('WAVE:a.ogg\nPREIMAGE:x.png\nBGIMAGE:bg.png\n')], 'a.tja'),
    }
    const image = (name: string) => new File(['x'], name)
    await expect(validateImages(prepared, image('x.png'), image('bg.png'))).resolves.toBeUndefined()
    await expect(validateImages(prepared, image('y.png'))).rejects.toMatchObject({
      code: 'TJA_PREIMAGE_MISMATCH',
    })
    await expect(validateImages(prepared, null, image('y.png'))).rejects.toMatchObject({
      code: 'TJA_BGIMAGE_MISMATCH',
    })
    const bare = { file: new File([tja('WAVE:a.ogg\n')], 'a.tja') }
    await expect(validateImages(bare, image('any.png'))).resolves.toBeUndefined()
    await expect(validateImages(bare, null, image('bg.png'))).rejects.toMatchObject({
      code: 'UPLOAD_FILES_INVALID',
    })
  })

  it('does not take BGIMAGE as the cover', async () => {
    const [chart] = await scanFolder([
      file('x.tja', tja('WAVE:x.ogg\nBGIMAGE:bg.png\n')),
      file('x.ogg'),
      file('bg.png'),
    ])
    expect(chart.cover).toBeNull()
  })

  it('reads a Shift_JIS TJA by the audio its WAVE names', async () => {
    // 「曲」 in Shift_JIS, as WAVE:曲.ogg
    const header = new Uint8Array([
      0x57, 0x41, 0x56, 0x45, 0x3a, 0x8b, 0xc8, 0x2e, 0x6f, 0x67, 0x67, 0x0a,
    ])
    const body = new TextEncoder().encode(tja(''))
    const data = new Uint8Array([...header, ...body])
    const [chart] = await scanFolder([file('jp/song.tja', data), file('jp/曲.ogg')])
    expect(chart.audio?.name).toBe('曲.ogg')
    expect(chart.missing).toEqual([])
  })
})

describe('lyrics', () => {
  it('takes the file LYRICS names from the folder, as UTF-8', async () => {
    // 「歌」 in Shift-JIS, then a line of ASCII.
    const shiftJis = new Uint8Array([
      0x5b, 0x30, 0x30, 0x3a, 0x30, 0x31, 0x2e, 0x30, 0x30, 0x5d, 0x89, 0xcc, 0x0a,
    ])
    const [a, b, c] = await scanFolder([
      file('a/a.tja', tja('WAVE:a.ogg\nLYRICFILE:lyrics\\Song.LRC , other.lrc\n')),
      file('a/a.ogg'),
      file('a/lyrics/song.lrc', shiftJis),
      file('b/b.tja', tja('WAVE:b.ogg\nLYRICS:gone.srt\n')),
      file('b/b.ogg'),
      file('c/c.tja', tja('WAVE:c.ogg\n')),
      file('c/c.ogg'),
      file('c/c.lrc'),
    ])
    expect(a.lyrics?.name).toBe('Song.LRC')
    expect(await a.lyrics?.text()).toBe('[00:01.00]歌\n')
    expect(a.missing).toEqual([])
    expect(b.lyrics).toBeNull()
    expect(b.missing).toEqual([{ header: 'LYRICS', value: 'gone.srt' }])
    // A chart takes no lyrics its headers do not name.
    expect(c.lyrics).toBeNull()
  })

  it('checks a chosen lyric file against LYRICS', async () => {
    const prepared = (headers: string) => ({ file: new File([tja(headers)], 'a.tja') })
    const lyrics = new File(['x'], 'a.ass')
    await expect(validateLyrics(prepared('LYRICS:sub/a.ass\n'), lyrics)).resolves.toBeUndefined()
    await expect(validateLyrics(prepared(''), null)).resolves.toBeUndefined()
    await expect(validateLyrics(prepared(''), lyrics)).rejects.toMatchObject({
      code: 'UPLOAD_FILES_INVALID',
    })
    await expect(validateLyrics(prepared('LYRICS:b.ass\n'), lyrics)).rejects.toMatchObject({
      code: 'TJA_LYRICS_MISMATCH',
    })
    await expect(validateLyrics(prepared('LYRICS:a.ass,b.ass\n'), lyrics)).rejects.toMatchObject({
      code: 'TJA_LYRICS_MULTIPLE',
    })
  })
})
