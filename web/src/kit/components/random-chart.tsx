import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { ShuffleIcon } from '@phosphor-icons/react'
import { api } from '../api/client'
import { endpoints } from '../api/endpoints'
import type { ChartList } from '../api/types'
import { Button } from './ui/button'

/**
 * Opens one chart drawn by the server from those the list's search and filters match
 * (`order=random`): for a player who does not know what to play next.
 */
export function RandomChart({
  query,
  disabled,
}: {
  /** The list's search and filters, without its page and order. */
  query: { q: string; [filter: string]: string | number | undefined }
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [state, setState] = useState<'idle' | 'busy' | 'none' | 'failed'>('idle')
  const draw = async () => {
    setState('busy')
    try {
      const drawn = await api<ChartList>(
        endpoints.chartList({ ...query, page: 1, pageSize: 1, order: 'random' }),
      )
      const chart = drawn.items[0]
      if (!chart) return setState('none')
      setState('idle')
      window.scrollTo(0, 0)
      navigate(`/charts/${chart.id}`)
    } catch {
      setState('failed')
    }
  }
  return (
    <span className="inline-flex items-center gap-2">
      {(state === 'none' || state === 'failed') && (
        <span role="status" className="text-sm text-muted-foreground">
          {t(state === 'none' ? 'discovery.randomNone' : 'discovery.randomFailed')}
        </span>
      )}
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={disabled || state === 'busy'}
        onClick={() => void draw()}
      >
        <ShuffleIcon aria-hidden="true" className="size-4" />
        {t('discovery.random')}
      </Button>
    </span>
  )
}
