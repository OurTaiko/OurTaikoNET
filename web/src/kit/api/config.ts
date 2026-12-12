import { SOURCE, onAreaChange, type SourceId } from '../source'

// Browser requests stay on the website origin; the proxy selects the backend.
/** What belongs to the whole site: signing in, players. */
export const SITE_API_ROOT = '/api/v2'
export const sourceApi = (source: SourceId) => `${SITE_API_ROOT}/sources/${source}`
/** The song source being shown; follows it. */
export let API_ROOT = sourceApi(SOURCE)
onAreaChange(() => {
  API_ROOT = sourceApi(SOURCE)
})
