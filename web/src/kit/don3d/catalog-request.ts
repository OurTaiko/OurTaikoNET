import { api } from '../api/client'
import { SITE_API_ROOT } from '../api/config'
import { askSource } from '../distribution'
import type { DonCatalog, DonRoot } from './catalog'

// The 3D Don's catalog (GET /api/v2/don/catalog): what can be worn, every file named by its path
// under the distribution root. `root` is where this visitor reads those files (distribution.ts).
export type ServedDonCatalog = DonCatalog & { root: DonRoot }

// The catalog is the same for every page: read once, until a part is added (forgetDonCatalog).
// The server lets it be kept for a minute, so the read after a part was added goes past the
// browser's own copy (and renews it); other visitors see the part within that minute.
let catalogRequest: Promise<ServedDonCatalog> | null = null
let past: RequestInit | undefined
export function readDonCatalog(): Promise<ServedDonCatalog> {
  catalogRequest ??= Promise.all([
    api<DonCatalog>(`${SITE_API_ROOT}/don/catalog`, past),
    askSource(),
  ])
    .then(([catalog, root]) => ({ ...catalog, root }))
    .catch((e: unknown) => {
      catalogRequest = null
      throw e
    })
  return catalogRequest
}

/** Has the catalog read again by whoever asks next: an administrator added a part. */
export function forgetDonCatalog(): void {
  catalogRequest = null
  past = { cache: 'reload' }
}
