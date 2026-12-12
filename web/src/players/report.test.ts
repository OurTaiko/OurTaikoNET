import { expect, it } from 'vitest'
import { reportPeriods } from './report'

it('names this month and year and the ones before, in UTC', () => {
  expect(reportPeriods(new Date('2026-12-12T08:00:00Z'))).toEqual({
    thisMonth: '2026-12',
    lastMonth: '2026-11',
    thisYear: '2026',
    lastYear: '2025',
  })
  // January's month before is last year's December; the first hours of a month are still UTC's.
  expect(reportPeriods(new Date('2027-01-01T00:30:00Z'))).toMatchObject({
    thisMonth: '2027-01',
    lastMonth: '2026-12',
    lastYear: '2026',
  })
  expect(reportPeriods(new Date('2026-11-30T23:30:00-05:00')).thisMonth).toBe('2026-12')
})
