import { useCallback, useEffect, useState } from 'react'
import { usePaged } from './paged'
import { getSource, listSources } from '../client'
import type { SourceView } from '../client'

export type { SourceView }

/** Approved panels, newest first, a page at a time. */
export function useSources(pageSize = 24) {
  const fetchPage = useCallback(
    async (cursor: string | null, signal?: AbortSignal) =>
      (await listSources({ query: { limit: pageSize, cursor: cursor ?? undefined }, signal })).data,
    [pageSize],
  )
  return usePaged<SourceView>(fetchPage)
}

export type OneSource =
  | { status: 'loading' }
  | { status: 'ready'; source: SourceView }
  | { status: 'missing' }
  | { status: 'error' }

/** One approved panel with its balloons. */
export function useSource(id: string): OneSource {
  // Keyed by id, so a new id reads as loading without a reset in the effect.
  const [state, setState] = useState<{ id: string; value: OneSource } | null>(null)
  useEffect(() => {
    const abort = new AbortController()
    getSource({ path: { id }, signal: abort.signal })
      .then(({ data, response }) => {
        if (abort.signal.aborted) return
        if (data) setState({ id, value: { status: 'ready', source: data } })
        else setState({ id, value: { status: response?.status === 404 || response?.status === 400 ? 'missing' : 'error' } })
      })
      .catch(() => {
        if (!abort.signal.aborted) setState({ id, value: { status: 'error' } })
      })
    return () => {
      abort.abort()
    }
  }, [id])
  return state?.id === id ? state.value : { status: 'loading' }
}

/** "Bud Fisher, 1922" from a panel's credit fields. */
export function creditLine(s: Pick<SourceView, 'artist' | 'circa_year'>): string {
  return [s.artist, s.circa_year ?? undefined].filter((v) => v !== undefined && v !== '').join(', ')
}
