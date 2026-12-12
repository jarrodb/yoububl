import { useAuth0 } from '@auth0/auth0-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { getMe } from '../client'
import type { Me } from '../client'
import { MeContext } from './me-context'
import type { MeState } from './me-context'
import { problemDetail } from './problem'

interface Loaded {
  attempt: number
  me: Me | null
  error: string | null
}

/**
 * Loads GET /api/v1/me once signed in and shares it, so the top bar, the
 * handle gate, and the account page read one copy.
 */
export function MeProvider({ children }: { children: ReactNode }) {
  const { isAuthenticated } = useAuth0()
  const [attempt, setAttempt] = useState(0)
  const [loaded, setLoaded] = useState<Loaded | null>(null)

  useEffect(() => {
    if (!isAuthenticated) return
    const controller = new AbortController()
    void (async () => {
      let next: Loaded
      try {
        const res = await getMe({ signal: controller.signal })
        next = res.data
          ? { attempt, me: res.data, error: null }
          : { attempt, me: null, error: problemDetail(res.error, 'Your account could not be loaded.') }
      } catch {
        if (controller.signal.aborted) return
        next = { attempt, me: null, error: 'Your account could not be loaded. Check your connection.' }
      }
      if (!controller.signal.aborted) setLoaded(next)
    })()
    return () => {
      controller.abort()
    }
  }, [isAuthenticated, attempt])

  const refresh = useCallback(() => {
    setAttempt((n) => n + 1)
  }, [])
  const update = useCallback((me: Me) => {
    setLoaded((prev) => ({ attempt: prev?.attempt ?? 0, me, error: null }))
  }, [])

  const state = useMemo<MeState>(() => {
    if (!isAuthenticated) return { me: null, loading: false, error: null, refresh, update }
    const settled = loaded !== null && loaded.attempt === attempt
    return {
      // Keep showing the last account while a refresh runs.
      me: loaded?.me ?? null,
      loading: !settled,
      error: settled ? loaded.error : null,
      refresh,
      update,
    }
  }, [isAuthenticated, loaded, attempt, refresh, update])

  return <MeContext value={state}>{children}</MeContext>
}
