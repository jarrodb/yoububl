import { useCallback } from 'react'
import { listMemes } from '../client'
import type { MemeView } from '../client'
import { usePaged } from './paged'

export type { MemeView }

/** Published memes, newest first, a page at a time. */
export function useMemes(pageSize = 12) {
  const fetchPage = useCallback(
    async (cursor: string | null, signal?: AbortSignal) =>
      (await listMemes({ query: { limit: pageSize, cursor: cursor ?? undefined }, signal })).data,
    [pageSize],
  )
  return usePaged<MemeView>(fetchPage)
}
