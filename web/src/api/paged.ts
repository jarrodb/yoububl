import { useCallback, useEffect, useRef, useState } from 'react'

export interface PageOf<T> {
  items?: T[] | null
  next_cursor?: string | null
}

export type Paged<T> =
  | { status: 'loading'; items: T[] }
  | { status: 'ready'; items: T[]; next: string | null; loadingMore: boolean }
  | { status: 'error'; items: T[] }

/**
 * A cursor-paged list: the first page on mount, more() for the next, and
 * refresh() to fetch the pages on screen again.
 *
 * more() and refresh() run one at a time, in the order asked, and each reads
 * the list as it is when its turn comes. A refresh that overlaps a More
 * therefore replaces the pages it fetched again and More appends to that
 * result, rather than one overwriting the other. A change of fetchPage, or
 * unmount, drops whatever is still waiting.
 */
export function usePaged<T>(fetchPage: (cursor: string | null, signal?: AbortSignal) => Promise<PageOf<T> | undefined>) {
  const [state, setState] = useState<Paged<T>>({ status: 'loading', items: [] })
  // What the list is now, for operations that start later than the render that asked for them.
  const current = useRef(state)
  const commit = useCallback((next: Paged<T>) => {
    current.current = next
    setState(next)
  }, [])
  // How many pages are on screen, so refresh() can fetch as many again.
  const pages = useRef(1)
  // Bumped when the list starts over or goes away; an operation from an earlier one does nothing.
  const generation = useRef(0)
  const queue = useRef<Promise<void>>(Promise.resolve())
  const moreQueued = useRef(false)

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
    generation.current += 1
    pages.current = 1
    moreQueued.current = false
    load(null, abort.signal)
      .then((data) => {
        if (!abort.signal.aborted) commit({ status: 'ready', items: data.items ?? [], next: data.next_cursor ?? null, loadingMore: false })
      })
      .catch(() => {
        if (!abort.signal.aborted) commit({ status: 'error', items: [] })
      })
    return () => {
      abort.abort()
      generation.current += 1
    }
  }, [load, commit])

  /** Runs op after the ones already waiting, unless the list has started over by then. */
  const enqueue = useCallback((op: (alive: () => boolean) => Promise<void>): Promise<void> => {
    const gen = generation.current
    const alive = () => generation.current === gen
    queue.current = queue.current.then(() => (alive() ? op(alive) : undefined)).catch(() => undefined)
    return queue.current
  }, [])

  const more = useCallback(() => {
    const now = current.current
    if (now.status !== 'ready' || !now.next || now.loadingMore || moreQueued.current) return
    moreQueued.current = true
    void enqueue(async (alive) => {
      moreQueued.current = false
      const cur = current.current
      if (cur.status !== 'ready' || !cur.next) return
      commit({ ...cur, loadingMore: true })
      try {
        const data = await load(cur.next)
        if (!alive()) return
        const latest = current.current
        if (latest.status !== 'ready') return
        pages.current += 1
        commit({ status: 'ready', items: [...latest.items, ...(data.items ?? [])], next: data.next_cursor ?? null, loadingMore: false })
      } catch {
        if (!alive()) return
        const latest = current.current
        if (latest.status === 'ready') commit({ ...latest, loadingMore: false })
      }
    })
  }, [load, enqueue, commit])

  /**
   * Fetches again the pages now on screen and swaps them in, with no loading
   * state. For lists whose image URLs expire. A failure keeps what is shown.
   */
  const refresh = useCallback(
    () =>
      enqueue(async (alive) => {
        if (current.current.status !== 'ready') return
        let items: T[] = []
        let cursor: string | null = null
        let next: string | null = null
        try {
          for (let i = 0; i < pages.current; i++) {
            const data = await load(cursor)
            items = [...items, ...(data.items ?? [])]
            next = data.next_cursor ?? null
            if (next === null) break
            cursor = next
          }
        } catch {
          return
        }
        if (!alive()) return
        commit({ status: 'ready', items, next, loadingMore: false })
      }),
    [load, enqueue, commit],
  )

  return { state, more, refresh }
}
