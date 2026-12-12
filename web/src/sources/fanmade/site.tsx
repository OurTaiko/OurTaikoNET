// What this site gives OurTaikoSiteKit's shared pages (see the kit's site.tsx).
import type { Site } from '@sitekit/site'
import type { Chart } from '@fanmade/api/types'
import { ChartCard } from '@fanmade/components/chart-card'
import { ChartSearch, chartOrders, useChartOrderLabels } from '@fanmade/components/chart-search'
import { EditMetadata } from './edit-metadata'
import { UploadPage } from './upload'

export const site: Site = {
  brand: 'Fanmade',
  canUpload: () => true,
  chartCard: (chart) => <ChartCard chart={chart as Chart} />,
  chartOrders,
  useChartOrderLabels,
  chartSearch: (props) => <ChartSearch {...props} />,
  EditMetadata: ({ chart, onSaved, ...props }) => (
    <EditMetadata {...props} chart={chart as Chart} onSaved={onSaved} />
  ),
  UploadPage,
}
