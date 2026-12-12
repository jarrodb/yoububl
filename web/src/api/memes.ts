import { useCallback } from 'react'
import { listMemes } from '../client'
import type { MemeView } from '../client'
import { usePaged } from './paged'

export type { MemeView }

export type MemeOrder = 'mix' | 'new' | 'top'

/**
 * Published memes a page at a time. mix is a shuffle fixed by seed that leans
 * to recent memes; new is newest first; top is the most liked in the last 7
 * days. Each meme says whether the caller likes it, so the page that shows the
 * list mounts it again when sign-in changes.
 */
export function useMemes(order: MemeOrder, seed: number, pageSize = 12) {
  const fetchPage = useCallback(
    async (cursor: string | null, signal?: AbortSignal) =>
      (
        await listMemes({
          query: { limit: pageSize, cursor: cursor ?? undefined, order, seed: order === 'mix' ? seed : undefined },
          signal,
        })
      ).data,
    [pageSize, order, seed],
  )
  return usePaged<MemeView>(fetchPage)
}

let pageSeed: number | undefined

/** A fresh shuffle key. */
export function newSeed(): number {
  return crypto.getRandomValues(new Uint32Array(1))[0] ?? 1
}

/**
 * The Mix shuffle key for this page load: kept in memory, so going into the
 * builder and back keeps the order, and a reload or a new visit shuffles
 * again.
 */
export function pageLoadSeed(): number {
  pageSeed ??= newSeed()
  return pageSeed
}

/** Replaces this page load's key, for the shuffle button. */
export function reseed(): number {
  pageSeed = newSeed()
  return pageSeed
}
