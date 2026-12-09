import { useTranslation } from 'react-i18next'
import { useId, useRef, type ReactNode, type Ref } from 'react'
import { CheckCircleIcon, XIcon } from '@phosphor-icons/react'
import { cn } from 'cn'
import { Button, buttonVariants } from './ui/button'

/** A file's size as the upload rules give it: KiB under a mebibyte, MiB with one decimal above. */
export function fileSize(bytes: number) {
  return bytes < 1048576
    ? `${Math.max(1, Math.round(bytes / 1024))} KiB`
    : `${(bytes / 1048576).toFixed(1)} MiB`
}

/**
 * One file of an upload: a row with the kind's icon, its title, its rules (or the chosen file's name
 * and size) and a button that opens the file chooser. What is chosen can be shown below the row
 * (`children`), so an empty slot stays one row high.
 */
export function FileSlot({
  icon,
  title,
  hint,
  file,
  accept,
  chooseLabel,
  removeLabel,
  onChoose,
  onRemove,
  disabled = false,
  error,
  inputRef,
  children,
}: {
  icon: ReactNode
  title: string
  /** The rules, or what the upload keeps when nothing is chosen. */
  hint: string
  file: File | null
  accept: string
  /** The input's accessible name. */
  chooseLabel: string
  removeLabel?: string
  onChoose: (file: File) => void
  /** Leave out where a chosen file can only be replaced, not taken away. */
  onRemove?: () => void
  disabled?: boolean
  error?: string
  inputRef?: Ref<HTMLInputElement>
  children?: ReactNode
}) {
  const { t } = useTranslation()
  const id = useId()
  const own = useRef<HTMLInputElement>(null)
  const describedBy = `${id}-hint${error ? ` ${id}-error` : ''}`
  return (
    <div
      className={cn(
        'flex min-w-0 flex-col gap-3 rounded-[20px] border p-3 transition-colors',
        file && 'border-primary/40 bg-primary/5',
        error && 'border-destructive/50',
      )}
    >
      <div className="flex min-w-0 items-center gap-3">
        <div
          className={cn(
            'relative grid size-12 shrink-0 place-items-center rounded-[14px] bg-muted text-muted-foreground [&_svg]:size-6',
            file && 'bg-primary/10 text-primary',
          )}
          aria-hidden="true"
        >
          {icon}
          {file && (
            <CheckCircleIcon
              weight="fill"
              className="absolute -right-1 -bottom-1 !size-5 rounded-full bg-card text-primary"
            />
          )}
        </div>
        <div className="min-w-0 flex-1">
          <p className="text-sm font-bold">{title}</p>
          {file ? (
            <p className="flex min-w-0 gap-1.5 text-xs text-muted-foreground">
              <span className="min-w-0 truncate text-foreground" title={file.name}>
                {file.name}
              </span>
              <span className="shrink-0">· {fileSize(file.size)}</span>
            </p>
          ) : null}
          <p
            id={`${id}-hint`}
            className={cn('text-xs leading-5 text-muted-foreground', file && 'sr-only')}
          >
            {hint}
          </p>
        </div>
        <label
          className={cn(
            buttonVariants({ variant: file ? 'ghost' : 'secondary', size: 'sm' }),
            'cursor-pointer has-[:focus-visible]:ring-3 has-[:focus-visible]:ring-ring/30',
            disabled && 'pointer-events-none opacity-50',
          )}
        >
          {file ? t('messages.replaceFile') : t('messages.choose')}
          <input
            ref={(node) => {
              own.current = node
              if (typeof inputRef === 'function') inputRef(node)
              else if (inputRef) inputRef.current = node
            }}
            type="file"
            className="sr-only"
            accept={accept}
            disabled={disabled}
            aria-label={chooseLabel}
            aria-describedby={describedBy}
            aria-invalid={!!error}
            onChange={(event) => {
              const chosen = event.target.files?.[0] ?? null
              // The same file may be chosen again after it was removed or refused.
              event.target.value = ''
              if (chosen) onChoose(chosen)
            }}
          />
        </label>
        {file && onRemove && (
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            disabled={disabled}
            aria-label={removeLabel}
            title={removeLabel}
            onClick={() => {
              if (own.current) own.current.value = ''
              onRemove()
            }}
          >
            <XIcon />
          </Button>
        )}
      </div>
      {error && (
        <p id={`${id}-error`} role="alert" className="px-1 text-sm text-destructive">
          {error}
        </p>
      )}
      {children}
    </div>
  )
}
