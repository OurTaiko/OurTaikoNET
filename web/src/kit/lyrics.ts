import { t } from './i18n'
import { ValidationError } from './validation-error'

/** The largest lyric file a chart may carry, as UTF-8 (the server's tja.MaxLyrics). */
export const maxLyrics = 1024 * 1024

/** The lyric formats the game reads. */
export const lyricsAccept = '.lrc,.srt,.vtt,.ass,.ssa'
export const isLyricsFilename = (name: string) => /\.(lrc|srt|vtt|ass|ssa)$/i.test(name)

/**
 * The lyric files a UTF-8 TJA names, as the game reads them: the first LYRICS or LYRICFILE
 * (OpenTaiko's name) header before the first #START that names any, split at commas.
 */
export function lyricFiles(text: string): string[] {
  for (const raw of text.replace(/\r\n/g, '\n').split('\n')) {
    const s = raw.split('//', 1)[0].trim()
    if (s.startsWith('#START')) break
    const colon = s.indexOf(':')
    if (colon < 0 || !/^(LYRICS|LYRICFILE)$/i.test(s.slice(0, colon).trim())) continue
    const files = s
      .slice(colon + 1)
      .split(',')
      .map((file) => file.trim())
      .filter(Boolean)
    if (files.length) return files
  }
  return []
}

const decoders: [number[], string][] = [
  [[0xef, 0xbb, 0xbf], 'utf-8'],
  [[0xff, 0xfe], 'utf-16le'],
  [[0xfe, 0xff], 'utf-16be'],
]

/**
 * The text of a lyric file as the game reads one beside a local chart: by its BOM, else UTF-8,
 * else Shift-JIS; null when it is none of these, or has NUL or damaged characters.
 */
function decodeLyrics(data: Uint8Array): string | null {
  const bom = decoders.find(([mark]) => mark.every((byte, i) => data[i] === byte))
  const attempts: [string, Uint8Array][] = bom
    ? [[bom[1], data.subarray(bom[0].length)]]
    : [
        ['utf-8', data],
        ['shift_jis', data],
      ]
  for (const [encoding, bytes] of attempts) {
    try {
      const text = new TextDecoder(encoding, { fatal: true, ignoreBOM: true }).decode(bytes)
      if (!text.includes('\u0000') && !text.includes('\uFFFD')) return text
    } catch {
      /* Not this encoding. */
    }
  }
  return null
}

/**
 * A chosen lyric file as the site takes it: UTF-8 without a BOM. A file in another encoding
 * the game reads (UTF-16 with a BOM, Shift-JIS) is converted, and one it cannot read refused.
 */
export async function readLyrics(file: File): Promise<File> {
  if (!isLyricsFilename(file.name))
    throw new ValidationError('UPLOAD_FILES_INVALID', t('folderUpload.lyricsType'))
  const text = decodeLyrics(new Uint8Array(await file.arrayBuffer()))
  const data = text === null ? null : new TextEncoder().encode(text)
  if (!data?.length || data.length > maxLyrics)
    throw new ValidationError('LYRICS_INVALID', t('folderUpload.lyricsUnreadable'))
  return new File([data as BlobPart], file.name, {
    type: 'text/plain',
    lastModified: file.lastModified,
  })
}

/**
 * The first sung lines of a lyric file, as a reader would see them: without LRC times and karaoke
 * marks, SRT and VTT cue numbers and timings, or ASS styles and override tags. The upload form shows
 * them, so a file in a wrong encoding or format shows itself before it is sent.
 */
export function lyricsExcerpt(text: string, count = 4): string[] {
  const lines: string[] = []
  const rows = text.split(/\r?\n/)
  const ass = rows.some((row) => /^\s*Dialogue\s*:/i.test(row))
  for (const row of rows) {
    let line = row.trim()
    if (ass) {
      const dialogue = /^Dialogue\s*:(.*)$/i.exec(line)
      if (!dialogue) continue
      // Nine fields come before the text, which may hold commas itself.
      line = dialogue[1]
        .split(',')
        .slice(9)
        .join(',')
        .replace(/\{[^}]*\}/g, '')
        .replace(/\\[Nn]/g, ' ')
        .replace(/\\h/g, ' ')
    } else {
      if (/^WEBVTT\b|^NOTE\b|^\d+$|-->/.test(line)) continue
      line = line
        .replace(/\[\d+:\d+(?:[.:]\d+)?\]/g, '')
        .replace(/<\d+:\d+(?:[.:]\d+)?>/g, '')
        .replace(/<\/?[a-z][^>]*>/gi, '')
      // An LRC tag line such as [ar:…] or [offset:…].
      if (/^\[[a-z]+:.*\]$/i.test(line)) continue
    }
    line = line.trim()
    if (line) lines.push(line)
    if (lines.length === count) break
  }
  return lines
}
