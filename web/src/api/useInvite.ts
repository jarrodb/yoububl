import { useEffect, useState } from 'react'
import { previewInvite } from './boards'
import type { InvitePreview } from './boards'

export type OneInvite =
  | { status: 'loading' }
  | { status: 'ready'; invite: InvitePreview }
  | { status: 'gone' }
  | { status: 'error' }

/**
 * What an invite link is for. Asked once sign-in is settled and again when it
 * flips, because the answer says whether the signed-in caller already belongs.
 */
export function useInvite(token: string, authReady: boolean, signedIn: boolean): OneInvite {
  const asked = `${token}|${String(signedIn)}`
  const [state, setState] = useState<{ asked: string; value: OneInvite } | null>(null)
  useEffect(() => {
    if (!authReady) return
    const abort = new AbortController()
    void previewInvite(token, abort.signal).then((out) => {
      if (abort.signal.aborted) return
      if (out.ok) setState({ asked, value: { status: 'ready', invite: out.data } })
      else setState({ asked, value: { status: out.problem.status === 404 || out.problem.status === 400 ? 'gone' : 'error' } })
    })
    return () => {
      abort.abort()
    }
  }, [token, asked, authReady])
  return state?.asked === asked ? state.value : { status: 'loading' }
}
