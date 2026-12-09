import { describe, expect, it } from 'vitest'
import { lyricFiles, lyricsExcerpt, maxLyrics, readLyrics } from './lyrics'

describe('lyric files a TJA names', () => {
  it('reads the first LYRICS or LYRICFILE naming any, as the game does', () => {
    expect(lyricFiles('TITLE:A\nWAVE:a.ogg\n#START\n#END\n')).toEqual([])
    expect(lyricFiles('lyricfile: a.vtt , b.vtt ,\r\n')).toEqual(['a.vtt', 'b.vtt'])
    expect(lyricFiles('LYRICS:\nLYRICS:sub\\a.ass // x\nLYRICS:late.lrc\n')).toEqual(['sub\\a.ass'])
    expect(lyricFiles('#START\nLYRICS:in.lrc\n')).toEqual([])
  })
})

describe('reading a lyric file', () => {
  it('keeps UTF-8 without its BOM', async () => {
    const file = new File([new Uint8Array([0xef, 0xbb, 0xbf]), '[00:01.00]歌'], 'a.lrc')
    const read = await readLyrics(file)
    expect(read.name).toBe('a.lrc')
    expect(new Uint8Array(await read.arrayBuffer())[0]).toBe(0x5b)
    expect(await read.text()).toBe('[00:01.00]歌')
  })
  it('converts UTF-16 with a BOM and Shift-JIS, as the game reads them', async () => {
    const utf16 = new File([new Uint8Array([0xff, 0xfe, 0x4c, 0x6b])], 'a.vtt')
    expect(await (await readLyrics(utf16)).text()).toBe('歌')
    const shiftJis = new File([new Uint8Array([0x89, 0xcc])], 'a.ass')
    expect(await (await readLyrics(shiftJis)).text()).toBe('歌')
  })
  it('refuses other files and those too large or unreadable', async () => {
    await expect(readLyrics(new File(['x'], 'a.txt'))).rejects.toMatchObject({
      code: 'UPLOAD_FILES_INVALID',
    })
    await expect(readLyrics(new File([], 'a.srt'))).rejects.toMatchObject({
      code: 'LYRICS_INVALID',
    })
    await expect(readLyrics(new File(['a'.repeat(maxLyrics + 1)], 'a.srt'))).rejects.toMatchObject({
      code: 'LYRICS_INVALID',
    })
  })
})

describe('the start of a lyric file as the upload form shows it', () => {
  it('drops LRC times, karaoke marks and tags', () => {
    const lrc =
      '[ar:Someone]\n[offset:+100]\n[00:00.50]<00:00.50>か<00:00.80>な\n\n[00:02.00][00:09.00]うた\n'
    expect(lyricsExcerpt(lrc)).toEqual(['かな', 'うた'])
  })
  it('drops SRT and VTT numbers, timings and markup', () => {
    const srt =
      '1\n00:00:01,000 --> 00:00:02,000\n<i>one</i>\n\n2\n00:00:03,000 --> 00:00:04,000\ntwo\n'
    expect(lyricsExcerpt(srt)).toEqual(['one', 'two'])
    expect(lyricsExcerpt('WEBVTT\n\nNOTE x\n\n00:01.000 --> 00:02.000\n<c.big>hi</c>\n')).toEqual([
      'hi',
    ])
  })
  it('reads ASS dialogue text only, commas and all', () => {
    const ass =
      '[Script Info]\nTitle: x\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n' +
      'Dialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,{\\k20}ha{\\k30}i, yes\\Nnext\n'
    expect(lyricsExcerpt(ass)).toEqual(['hai, yes next'])
  })
  it('stops at the count', () => {
    expect(lyricsExcerpt('a\nb\nc', 2)).toEqual(['a', 'b'])
  })
})
