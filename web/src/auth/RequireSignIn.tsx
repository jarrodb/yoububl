import { useAuth0 } from '@auth0/auth0-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { useLocation } from 'react-router'
import { useSignIn } from './actions'

/** Sends a signed-out visitor to sign-in and brings them back to this page. */
export function RequireSignIn({ children }: { children: ReactNode }) {
  const { isLoading, isAuthenticated } = useAuth0()
  const signIn = useSignIn()
  const { pathname, search } = useLocation()
  const started = useRef(false)
  const [failed, setFailed] = useState(false)

  const start = useCallback(() => {
    started.current = true
    setFailed(false)
    signIn(pathname + search).catch(() => {
      started.current = false
      setFailed(true)
    })
  }, [signIn, pathname, search])

  useEffect(() => {
    if (isLoading || isAuthenticated || started.current || failed) return
    start()
  }, [isLoading, isAuthenticated, failed, start])

  if (!isAuthenticated) {
    if (failed) {
      return (
        <div className="status" role="alert">
          <p>Sign-in did not start.</p>
          <button type="button" className="button" onClick={start}>
            Try again
          </button>
        </div>
      )
    }
    return (
      <p className="status" role="status">
        {isLoading ? 'Loading' : 'Taking you to sign in'}
      </p>
    )
  }
  return children
}
