import type { Problem } from '../client'
import { problemDetail } from '../auth/problem'

const SHAPE = /^[a-z0-9_]+$/

/** The same rule the API enforces, for feedback before a request is sent. */
export function validateHandle(handle: string): string | null {
  if (handle === '') return 'Enter a handle.'
  if (!SHAPE.test(handle)) return 'Use a to z, 0 to 9, and underscore only.'
  if (handle.length < 3) return 'Use at least 3 characters.'
  if (handle.length > 20) return 'Use 20 characters or fewer.'
  return null
}

const byCode: Record<string, string> = {
  handle_taken: 'That handle is taken.',
  handle_reserved: 'That handle is not available.',
  invalid_handle: 'Use 3 to 20 characters: a to z, 0 to 9, and underscore.',
  handle_cooldown: 'You changed your handle recently. Try again later.',
  suspended: 'Your account is suspended.',
}

/** The API's own words when it sends them, else a line for the code. */
export function handleErrorMessage(error: Problem | undefined): string {
  const fallback = (error?.code && byCode[error.code]) ?? 'The handle could not be saved. Try again.'
  return problemDetail(error, fallback)
}
