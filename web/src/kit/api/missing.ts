import { ApiError } from './request'

/** Whether a failed read says the thing asked for is not there (deleted, hidden, never was). */
export function isMissing(error: unknown) {
  return error instanceof ApiError && (error.status === 404 || error.status === 410)
}
