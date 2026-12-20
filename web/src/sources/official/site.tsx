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

function IdentifierRecord({ chart }: { chart: Chart }) {
  const { t } = useTranslation()
  return (
    <>
      {chart.nijiiroId != null && (
        <div>
          <dt>{t('messages.nijiiroId')}</dt>
          <dd data-testid="detail-nijiiro">{chart.nijiiroId}</dd>
        </div>
      )}
      {chart.officialId && (
        <div>
          <dt>{t('messages.officialId')}</dt>
          <dd>{chart.officialId}</dd>
        </div>
      )}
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
        ...filters,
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
  chartRecord: (chart) => <IdentifierRecord chart={chart as Chart} />,
}
