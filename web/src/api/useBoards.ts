import { useCallback, useEffect, useState } from 'react'
import { fetchBoard, fetchMyBoards } from './boards'
import type { Board } from './boards'

export type OneBoard =
  | { status: 'loading' }
  | { status: 'ready'; board: Board }
  | { status: 'missing' }
  | { status: 'error' }

/**
 * One board by short ID. A board is visible to its members only, so the
 * request waits for sign-in and asks again when it flips. refetch() asks
 * again without a loading state, for counts after the members change.
 */
export function useBoard(id: string, authReady: boolean, signedIn: boolean): { board: OneBoard; refetch: () => void } {
  const asked = `${id}|${String(signedIn)}`
  const [state, setState] = useState<{ asked: string; value: OneBoard } | null>(null)
  const [tick, setTick] = useState(0)
  const refetch = useCallback(() => {
    setTick((n) => n + 1)
  }, [])
  useEffect(() => {
    if (!authReady || !signedIn || id === '') return
    const abort = new AbortController()
    void fetchBoard(id, abort.signal).then((out) => {
      if (abort.signal.aborted) return
      if (out.ok) setState({ asked, value: { status: 'ready', board: out.data } })
      else setState({ asked, value: { status: out.problem.status === 404 || out.problem.status === 400 ? 'missing' : 'error' } })
    })
    return () => {
      abort.abort()
    }
  }, [id, asked, authReady, signedIn, tick])
  return { board: state?.asked === asked ? state.value : { status: 'loading' }, refetch }
}

export type AllBoards = { status: 'idle' | 'loading' | 'error'; boards: Board[] } | { status: 'ready'; boards: Board[] }

const MAX_PAGES = 10

/**
 * Every board the signed-in user belongs to, for the builder's Save to. Idle
 * until `enabled`, which is when a session exists.
 */
export function useAllBoards(enabled: boolean): AllBoards & { reload: () => void } {
  const [state, setState] = useState<AllBoards>({ status: 'loading', boards: [] })
  const [tick, setTick] = useState(0)
  // reload() asks again, and shows the list as loading until it answers.
  const reload = useCallback(() => {
    setState({ status: 'loading', boards: [] })
    setTick((n) => n + 1)
  }, [])
  useEffect(() => {
    if (!enabled) return
    const abort = new AbortController()
    void (async () => {
      let boards: Board[] = []
      let cursor: string | null = null
      for (let page = 0; page < MAX_PAGES; page++) {
        const out = await fetchMyBoards(cursor, 100, abort.signal)
        if (abort.signal.aborted) return
        if (!out.ok) {
          setState({ status: 'error', boards })
          return
        }
        boards = [...boards, ...(out.data.items ?? [])]
        cursor = out.data.next_cursor ?? null
        if (cursor === null) break
      }
      setState({ status: 'ready', boards })
    })()
    return () => {
      abort.abort()
    }
  }, [enabled, tick])
  return enabled ? { ...state, reload } : { status: 'idle', boards: [], reload }
}
