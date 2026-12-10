import { useEffect, useRef } from 'react'

/**
 * Calls more() when the returned element comes within a screen of the
 * viewport, while canLoad holds. Attach the ref to an element at the end of
 * a list; keep a button there too for browsers without IntersectionObserver.
 */
export function useLoadMore<T extends Element>(canLoad: boolean, more: () => void) {
  const ref = useRef<T>(null)
  useEffect(() => {
    const el = ref.current
    if (!el || !canLoad || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) more()
      },
      { rootMargin: '100% 0px' },
    )
    io.observe(el)
    return () => {
      io.disconnect()
    }
  }, [canLoad, more])
  return ref
}
