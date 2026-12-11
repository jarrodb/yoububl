import { useCallback, useEffect, useRef, useState } from 'react'
import { fetchMeme } from './saved'
import type { MemeDetail } from './saved'

export type OneMeme =
  | { status: 'loading' }
  | { status: 'ready'; meme: MemeDetail }
  | { status: 'missing' }
  | { status: 'error' }

/**
 * One meme by short ID. Waits for the sign-in check to finish and asks again
 * when it flips, because the author alone can see a hidden meme and that
 * needs the token on the request. A board meme's image URL is signed and
 * expires, so refetch() swaps in fresh ones and returns the new image path.
 */
export function useMeme(id: string, authReady: boolean, signedIn: boolean): { meme: OneMeme; refetch: () => Promise<string | null> } {
  // Keyed by what was asked, so a new id or session reads as loading without a reset in the effect.
  const asked = `${id}|${String(signedIn)}`
  const [state, setState] = useState<{ asked: string; value: OneMeme } | null>(null)
  // refetch() asks again without showing the loading state; the meme stays on screen meanwhile. It answers
  // with the meme's image path as it is now (a fresh signed one for a board meme), or null when the ask failed.
  // The answer is used only while the page is still on the meme and session that asked: a refresh for meme A
  // that lands after the page moved on to meme B must not put A's data (or its spinner) in B's place.
  const current = useRef(asked)
  useEffect(() => {
    current.current = asked
  })
  const refetch = useCallback(async (): Promise<string | null> => {
    const out = await fetchMeme(id)
    if (current.current !== asked) return null
    if (!out.ok) {
      // Gone for this viewer (left or removed from the board, or hidden): stop showing what the server now refuses.
      // A transient failure keeps the meme on screen.
      if (out.problem.status === 404 || out.problem.status === 400) setState({ asked, value: { status: 'missing' } })
      return null
    }
    setState({ asked, value: { status: 'ready', meme: out.data } })
    return out.data.image
  }, [id, asked])
  useEffect(() => {
    if (!authReady) return
    const abort = new AbortController()
    void fetchMeme(id, abort.signal).then((out) => {
      if (abort.signal.aborted) return
      if (out.ok) setState({ asked, value: { status: 'ready', meme: out.data } })
      else setState({ asked, value: { status: out.problem.status === 404 || out.problem.status === 400 ? 'missing' : 'error' } })
    })
    return () => {
      abort.abort()
    }
  }, [id, asked, authReady])
  return { meme: state?.asked === asked ? state.value : { status: 'loading' }, refetch }
}
