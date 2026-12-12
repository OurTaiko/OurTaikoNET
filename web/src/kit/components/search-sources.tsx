import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CaretRightIcon } from '@phosphor-icons/react'
import { sharedChartSearch } from '../chart-filters'
import { chartText } from '../chart-language'
import { chartQueries } from '../queries/charts'
import { SOURCE, sources } from '../source'
import { buttonVariants } from './ui/button'

// The other library's count and destination must use exactly the same filters.
// Request only one chart. If it's the only match in either library, offer it directly.
export function SearchSources({ params, total }: { params: URLSearchParams; total?: number }) {
  const { t, i18n } = useTranslation()
  const other = SOURCE === 'fanmade' ? 'official' : 'fanmade'
  const search = sharedChartSearch(params)
  const result = useQuery({
    ...chartQueries.list(
      { ...Object.fromEntries(search), q: search.get('q') ?? '', page: 1, pageSize: 1 },
      false,
      other,
    ),
    // Never show a previous keyword's count or suggest its song.
    placeholderData: undefined,
    // A missing count still leaves the link usable. Reuse fresh counts across pages.
    refetchOnMount: true,
    retry: false,
  })
  const matches = result.data
  const only = total === 0 && matches?.total === 1 ? matches.items[0] : undefined
  return (
    <nav aria-label={t('shell.source')} className="flex flex-wrap items-center gap-2">
      {sources.map(({ id }) =>
        id === SOURCE ? (
          <span
            key={id}
            aria-current="page"
            data-accent={id}
            className={buttonVariants({ variant: 'secondary', size: 'sm' })}
          >
            {t(`shell.${id}`)} {total}
          </span>
        ) : (
          <a
            key={id}
            href={`/${id}/?${search}`}
            data-accent={id}
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t(`shell.${id}`)} {matches?.total}
            <CaretRightIcon aria-hidden="true" />
          </a>
        ),
      )}
      {only && (
        <a
          href={`/${other}/charts/${encodeURIComponent(only.id)}`}
          className="min-w-0 max-w-full truncate rounded-sm text-sm font-semibold text-link hover:underline focus-visible:ring-2 focus-visible:ring-ring"
        >
          {t(`shell.${other}`)} · {chartText(only, i18n.resolvedLanguage).title}
        </a>
      )}
    </nav>
  )
}
