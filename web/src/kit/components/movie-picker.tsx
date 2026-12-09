import { useTranslation } from 'react-i18next'
import { useEffect, useState } from 'react'
import { FilmStripIcon } from '@phosphor-icons/react'
import { FileSlot } from './file-slot'

export function MoviePicker({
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
  const [preview, setPreview] = useState<{ file: File; url: string } | null>(null)
  const [unplayable, setUnplayable] = useState<File | null>(null)
  useEffect(() => {
    if (!file) return
    const url = URL.createObjectURL(file)
    setPreview({ file, url })
    return () => URL.revokeObjectURL(url)
  }, [file])
  return (
    <FileSlot
      icon={<FilmStripIcon />}
      title={title ?? t('messages.metadataMovie')}
      hint={hint}
      file={file}
      accept=".mp4,.webm,.mov"
      chooseLabel={t('messages.chooseBackgroundMovie')}
      removeLabel={t('messages.removeMovie')}
      disabled={disabled}
      onChoose={onChange}
      onRemove={() => onChange(null)}
    >
      {file && (
        <>
          {preview?.file === file && unplayable !== file && (
            <video
              src={preview.url}
              aria-label={t('messages.selectedMoviePreview')}
              className="max-h-48 self-center rounded-xl"
              controls
              muted
              playsInline
              preload="metadata"
              onError={() => setUnplayable(file)}
            />
          )}
          <p className="px-1 text-xs text-muted-foreground">
            {t('messages.movieWillBeTranscoded')}
          </p>
        </>
      )}
    </FileSlot>
  )
}
