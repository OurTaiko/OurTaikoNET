import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import { SITE_API_ROOT } from '../api/config'
import type { DonLook } from './catalog'
import { readDonCatalog, type ServedDonCatalog } from './catalog-request'

// A player's Don as they dressed it, with the catalog it is drawn from: what the corner Don of
// every page and the Don beside a chart player's lane both ask for.
export type PlayerDon = { catalog: ServedDonCatalog; look: DonLook }

export const donLookQuery = (userId: string) =>
  queryOptions({
    queryKey: ['don', 'look', userId],
    queryFn: async ({ signal }): Promise<PlayerDon> => {
      const [catalog, answer] = await Promise.all([
        readDonCatalog(),
        api<{ look: DonLook }>(`${SITE_API_ROOT}/users/${encodeURIComponent(userId)}/don`, {
          signal,
        }),
      ])
      return { catalog, look: answer.look }
    },
    staleTime: Infinity,
    gcTime: Infinity,
    retry: false, // an extra on every page: without it the page is as it was
  })
