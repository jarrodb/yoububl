/** A signed URL this close to running out is replaced before Download uses it. */
export const EXPIRY_MARGIN_MS = 30_000

/** Milliseconds until a signed image URL expires; null for a URL that carries no expiry. */
export function msUntilExpiry(image: string, now: number = Date.now()): number | null {
  const exp = Number(new URL(image, window.location.origin).searchParams.get('exp'))
  return Number.isFinite(exp) && exp > 0 ? exp * 1000 - now : null
}
