import { useEffect, useState } from 'react'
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
 * needs the token on the request.
 */
export function useMeme(id: string, authReady: boolean, signedIn: boolean): OneMeme {
  // Keyed by what was asked, so a new id or session reads as loading without a reset in the effect.
  const asked = `${id}|${String(signedIn)}`
  const [state, setState] = useState<{ asked: string; value: OneMeme } | null>(null)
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
  return state?.asked === asked ? state.value : { status: 'loading' }
}
