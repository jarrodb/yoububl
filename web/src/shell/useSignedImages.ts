import { useCallback, useEffect, useRef } from 'react'

/** How long the window must have been away before coming back refetches. */
export const AWAY_MS = 5 * 60 * 1000

/**
 * Calls refetch when the window comes back after being away for AWAY_MS.
 * Signed image URLs last ten minutes, so a page left open that long would
 * show broken images.
 */
export function useRefetchOnReturn(refetch: () => void, awayMs: number = AWAY_MS): void {
  const left = useRef<number | null>(null)
  const latest = useRef(refetch)
  useEffect(() => {
    latest.current = refetch
  })
  useEffect(() => {
    const leave = () => {
      left.current ??= Date.now()
    }
    const back = () => {
      const since = left.current
      left.current = null
      if (since !== null && Date.now() - since >= awayMs) latest.current()
    }
    const onVisibility = () => {
      if (document.visibilityState === 'hidden') leave()
      else back()
    }
    window.addEventListener('blur', leave)
    window.addEventListener('focus', back)
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      window.removeEventListener('blur', leave)
      window.removeEventListener('focus', back)
      document.removeEventListener('visibilitychange', onVisibility)
    }
  }, [awayMs])
}

/**
 * Keeps signed image URLs fresh: refetch on return after a long absence, and
 * once when an image fails to load. Put the returned handler on each img. It
 * answers whether it asked for fresh URLs: false when it had already, which
 * means the image is not served and the caller can say so.
 */
export function useSignedImages(refetch: () => void): () => boolean {
  const failed = useRef(false)
  const latest = useRef(refetch)
  useEffect(() => {
    latest.current = refetch
  })
  useRefetchOnReturn(
    useCallback(() => {
      // Fresh URLs: a later failure may refetch once more.
      failed.current = false
      latest.current()
    }, []),
  )
  return useCallback(() => {
    if (failed.current) return false
    failed.current = true
    latest.current()
    return true
  }, [])
}
