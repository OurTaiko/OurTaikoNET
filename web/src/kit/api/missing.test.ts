import { describe, expect, it } from 'vitest'
import { isMissing } from './missing'
import { ApiError } from './request'

describe('isMissing', () => {
  it('knows an answer that says the thing is not there', () => {
    expect(isMissing(new ApiError('gone', 0, 404, 'NOT_FOUND'))).toBe(true)
    expect(isMissing(new ApiError('gone', 0, 410))).toBe(true)
  })
  it('takes any other failure for a read that may work next time', () => {
    expect(isMissing(new ApiError('busy', 0, 503))).toBe(false)
    expect(isMissing(new ApiError('no answer'))).toBe(false)
    expect(isMissing(new Error('offline'))).toBe(false)
    expect(isMissing(null)).toBe(false)
  })
})
