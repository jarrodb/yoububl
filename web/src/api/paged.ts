import { useCallback, useEffect, useState } from 'react'

export interface PageOf<T> {
  items?: T[] | null
  next_cursor?: string | null
}

export type Paged<T> =
  | { status: 'loading'; items: T[] }
  | { status: 'ready'; items: T[]; next: string | null; loadingMore: boolean }
  | { status: 'error'; items: T[] }

/** A cursor-paged list: the first page on mount, more() for the next. */
export function usePaged<T>(fetchPage: (cursor: string | null, signal?: AbortSignal) => Promise<PageOf<T> | undefined>) {
  const [state, setState] = useState<Paged<T>>({ status: 'loading', items: [] })

  const load = useCallback(
    async (cursor: string | null, signal?: AbortSignal) => {
      const data = await fetchPage(cursor, signal)
      if (!data) throw new Error('no data')
      return data
    },
    [fetchPage],
  )

  useEffect(() => {
    const abort = new AbortController()
    load(null, abort.signal)
      .then((data) => {
        if (!abort.signal.aborted)
          setState({ status: 'ready', items: data.items ?? [], next: data.next_cursor ?? null, loadingMore: false })
      })
      .catch(() => {
        if (!abort.signal.aborted) setState({ status: 'error', items: [] })
      })
    return () => {
      abort.abort()
    }
  }, [load])

  const more = useCallback(() => {
    if (state.status !== 'ready' || !state.next || state.loadingMore) return
    const { items, next } = state
    setState({ ...state, loadingMore: true })
    load(next)
      .then((data) => {
        setState({ status: 'ready', items: [...items, ...(data.items ?? [])], next: data.next_cursor ?? null, loadingMore: false })
      })
      .catch(() => {
        setState({ status: 'ready', items, next, loadingMore: false })
      })
  }, [state, load])

  return { state, more }
}
