import { useTranslation } from 'react-i18next'
import { useEffect, useRef, useState } from 'react'
import { ImageIcon } from '@phosphor-icons/react'
import { coverFileError } from '../cover'
import { FileSlot } from './file-slot'

export function CoverPicker({
  file,
  onChange,
  title,
  disabled = false,
}: {
  file: File | null
  onChange: (file: File | null) => void
  title?: string
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const input = useRef<HTMLInputElement>(null)
  const [preview, setPreview] = useState<{ file: File; url: string } | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    if (!file) return
    const url = URL.createObjectURL(file)
    setPreview({ file, url })
    return () => URL.revokeObjectURL(url)
  }, [file])
  const refuse = (message: string) => {
    setError(message)
    onChange(null)
    if (input.current) input.current.value = ''
  }
  return (
    <FileSlot
      icon={<ImageIcon />}
      title={title ?? t('folderUpload.cover')}
      hint={t('folderUpload.coverHint')}
      file={file}
      accept=".jpg,.jpeg,.png,.webp"
      chooseLabel={t('messages.chooseJpgPngOrWebpCover')}
      removeLabel={t('messages.clearSelection')}
      disabled={disabled}
      error={error}
      inputRef={input}
      onChoose={(chosen) => {
        const message = coverFileError(chosen)
        setError(message)
        onChange(message ? null : chosen)
      }}
      onRemove={() => {
        setError('')
        onChange(null)
      }}
    >
      {file && preview?.file === file && (
        <>
          <img
            src={preview.url}
            alt={t('messages.selectedCoverPreview')}
            className="max-h-48 self-center rounded-xl object-contain"
            onError={() => refuse(t('messages.cannotReadCoverChooseAValidJpgPngOrWebpImage'))}
            onLoad={(event) => {
              const image = event.currentTarget
              if (
                image.naturalWidth * image.naturalHeight > 16_000_000 ||
                image.naturalWidth > 8192 ||
                image.naturalHeight > 8192
              )
                refuse(t('messages.coverMustNotExceed16MegapixelsOr8192PixelsOnEitherSide'))
            }}
          />
          <p className="px-1 text-xs text-muted-foreground">{t('folderUpload.coverCropNote')}</p>
        </>
      )}
    </FileSlot>
  )
}
