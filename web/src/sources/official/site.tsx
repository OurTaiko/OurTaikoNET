// What this site gives OurTaikoSiteKit's shared pages (see the kit's site.tsx): besides its
// card, search and own parts, the Nijiiro and official IDs on a chart's page.
import { useTranslation } from 'react-i18next'
import type { Site } from '@sitekit/site'
import type { Chart } from '@official/api/types'
import { ChartCard } from '@official/components/chart-card'
import { ChartSearch, chartOrders, useChartOrderLabels } from '@official/components/chart-search'
import { EditMetadata } from './edit-metadata'
import { UploadPage } from './upload'

const choice = (value: string | null) => (value === 'yes' || value === 'no' ? value : '')

function NijiiroStat({ chart }: { chart: Chart }) {
  const { t } = useTranslation()
  return (
    <div>
      <dt>{t('messages.nijiiroId')}</dt>
      <dd data-testid="detail-nijiiro">{chart.nijiiroId ?? '—'}</dd>
    </div>
  )
}

function IdentifierRecord({ chart }: { chart: Chart }) {
  const { t } = useTranslation()
  return (
    <>
      <dt>{t('messages.nijiiroId')}</dt>
      <dd className="tabular-nums">{chart.nijiiroId ?? t('db.none')}</dd>
      <dt>{t('messages.officialId')}</dt>
      <dd>{chart.officialId ?? t('db.none')}</dd>
    </>
  )
}

export const site: Site = {
  brand: 'Database',
  canUpload: (user) => !!user?.isAdmin,
  chartCard: (chart) => <ChartCard chart={chart as Chart} />,
  chartOrders,
  useChartOrderLabels,
  chartSearch: ({ filters, ...props }) => (
    <ChartSearch
      {...props}
      filters={{
        order: filters.order,
        category: filters.category,
        tag: filters.tag,
        event: filters.event,
        course: filters.course,
        level: filters.level,
        nijiiro: filters.nijiiro,
        files: filters.files,
      }}
    />
  ),
  readExtraFilters: (params) => ({
    nijiiro: choice(params.get('nijiiro')),
    files: choice(params.get('files')),
  }),
  EditMetadata: ({ chart, onSaved, ...props }) => (
    <EditMetadata {...props} chart={chart as Chart} onSaved={onSaved} />
  ),
  UploadPage,
  chartStats: (chart) => <NijiiroStat chart={chart as Chart} />,
  chartRecord: (chart) => <IdentifierRecord chart={chart as Chart} />,
}
