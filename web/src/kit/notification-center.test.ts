import { expect, it } from 'vitest'
import { together } from './notification-center'

const asked = (settings: Record<string, boolean>) => ({
  items: Object.entries(settings).map(([kind, enabled]) => ({ kind, enabled })),
})

it('makes one choice of a kind that several keepers of notices tell of', () => {
  expect(
    together([
      asked({ comment_reply: true, chart_upvotes: false }),
      asked({ comment_reply: true, chart_upvotes: true }),
      asked({ comment_reply: false, dan_comment: true }),
    ]),
  ).toEqual([
    { kind: 'comment_reply', enabled: false, keepers: ['fanmade', 'official', ''] },
    { kind: 'chart_upvotes', enabled: false, keepers: ['fanmade', 'official'] },
    { kind: 'dan_comment', enabled: true, keepers: [''] },
  ])
})
