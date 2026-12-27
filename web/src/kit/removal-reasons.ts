/** The rules a chart may break, as the API names them (POST …/charts/{id}/removal). */
export const removalReasons = [
  'official_content',
  'not_own_work',
  'inappropriate',
  'not_playable',
  'other',
] as const
export type RemovalReason = (typeof removalReasons)[number]

export const isRemovalReason = (reason: unknown): reason is RemovalReason =>
  removalReasons.includes(reason as RemovalReason)
