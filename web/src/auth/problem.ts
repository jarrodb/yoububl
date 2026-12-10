/**
 * The readable message of an API error: a problem+json `detail`, else the
 * first field error, else the fallback. Anything that is not a problem body
 * (a proxy page, a network failure) gets the fallback.
 */
export function problemDetail(error: unknown, fallback: string): string {
  if (typeof error !== 'object' || error === null) return fallback
  const record = error as Record<string, unknown>
  if (typeof record.detail === 'string' && record.detail !== '') return record.detail
  const fields = record.errors
  if (Array.isArray(fields)) {
    for (const field of fields as unknown[]) {
      if (typeof field !== 'object' || field === null) continue
      const detail = (field as Record<string, unknown>).detail
      if (typeof detail === 'string' && detail !== '') return detail
    }
  }
  return fallback
}
