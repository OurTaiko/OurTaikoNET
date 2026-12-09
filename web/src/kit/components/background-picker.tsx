import { useTranslation } from 'react-i18next'
import { useEffect, useState } from 'react'
import { ImageSquareIcon } from '@phosphor-icons/react'
import { FileSlot } from './file-slot'

/** The chart's background image, the file its TJA names with BGIMAGE. */
export function BackgroundPicker({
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
  useEffect(() => {
    if (!file) return
    const url = URL.createObjectURL(file)
    setPreview({ file, url })
    return () => URL.revokeObjectURL(url)
  }, [file])
  return (
    <FileSlot
      icon={<ImageSquareIcon />}
      title={title ?? t('folderUpload.background')}
      hint={hint}
      file={file}
      accept=".jpg,.jpeg,.png,.webp"
      chooseLabel={t('folderUpload.chooseBackground')}
      removeLabel={t('folderUpload.removeBackground')}
      disabled={disabled}
      onChoose={onChange}
      onRemove={() => onChange(null)}
    >
      {file && preview?.file === file && (
        <img
          src={preview.url}
          alt={t('folderUpload.background')}
          className="max-h-48 self-center rounded-xl object-contain"
        />
      )}
    </FileSlot>
  )
}
