import { useAuth0 } from '@auth0/auth0-react'
import { useCallback } from 'react'
import { useLocation } from 'react-router'

/** Starts sign-in and returns to `returnTo`, by default the current page. */
export function useSignIn(): (returnTo?: string) => Promise<void> {
  const { loginWithRedirect } = useAuth0()
  const location = useLocation()
  return useCallback(
    (returnTo?: string) =>
      loginWithRedirect({
        appState: { returnTo: returnTo ?? location.pathname + location.search + location.hash },
      }),
    [loginWithRedirect, location],
  )
}

/** Ends the session here and at Auth0, then lands on the home page. */
export function useSignOut(): () => Promise<void> {
  const { logout } = useAuth0()
  return useCallback(() => logout({ logoutParams: { returnTo: window.location.origin } }), [logout])
}
