import { useTranslation } from 'react-i18next'
import { useEffect, useState } from 'react'
import { ClosedCaptioningIcon } from '@phosphor-icons/react'
import { lyricsAccept, lyricsExcerpt } from '../lyrics'
import { FileSlot } from './file-slot'

/** The chart's lyric file, the one its TJA names with LYRICS. */
export function LyricsPicker({
  file,
  onChange,
  hint,
  title,
  disabled = false,
}: {
  file: File | null
  onChange: (file: File | null) => void
  hint: string
  title?: string
  disabled?: boolean
}) {
  const { t } = useTranslation()
  // The first sung lines, read from the text as it will be sent (UTF-8 already).
  const [excerpt, setExcerpt] = useState<{ file: File; lines: string[] } | null>(null)
  useEffect(() => {
    if (!file) return
    let live = true
    void file.text().then((text) => {
      const lines = lyricsExcerpt(text)
      if (live) setExcerpt({ file, lines })
    })
    return () => {
      live = false
    }
  }, [file])
  return (
    <FileSlot
      icon={<ClosedCaptioningIcon />}
      title={title ?? t('folderUpload.lyrics')}
      hint={hint}
      file={file}
      accept={lyricsAccept}
      chooseLabel={t('folderUpload.chooseLyrics')}
      removeLabel={t('folderUpload.removeLyrics')}
      disabled={disabled}
      onChoose={onChange}
      onRemove={() => onChange(null)}
    >
      {file && excerpt?.file === file && excerpt.lines.length > 0 && (
        <pre
          aria-label={t('folderUpload.lyricsExcerpt')}
          className="max-h-28 overflow-hidden rounded-[14px] bg-muted px-3 py-2 font-sans text-sm leading-6 whitespace-pre-wrap"
        >
          {excerpt.lines.join('\n')}
        </pre>
      )}
    </FileSlot>
  )
}
