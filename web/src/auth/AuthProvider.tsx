import { Auth0Provider, useAuth0 } from '@auth0/auth0-react'
import type { AppState } from '@auth0/auth0-react'
import { useLayoutEffect } from 'react'
import type { ReactNode } from 'react'
import { useNavigate } from 'react-router'
import { client } from '../client/client.gen'
import { useConfig } from '../config-context'
import { safeReturnTo } from './paths'

/**
 * Auth0 around the app. After sign-in the visitor returns to the page they
 * left (appState.returnTo). The session lives in localStorage with a rotating
 * refresh token, so a reload stays signed in without a round trip to Auth0.
 * Memory storage would need worker-src blob: in the CSP and a silent
 * sign-in iframe on every load, which the local Auth0 mock cannot answer.
 */
export function AuthProvider({ children }: { children: ReactNode }) {
  const config = useConfig()
  const navigate = useNavigate()
  return (
    <Auth0Provider
      domain={config.authDomain}
      clientId={config.authClientId}
      authorizationParams={{ redirect_uri: window.location.origin, audience: config.authAudience }}
      cacheLocation="localstorage"
      useRefreshTokens
      onRedirectCallback={(state?: AppState) => {
        void navigate(safeReturnTo((state as { returnTo?: unknown } | undefined)?.returnTo), { replace: true })
      }}
    >
      <TokenBridge />
      {children}
    </Auth0Provider>
  )
}

/**
 * Gives the generated client a token source while signed in. Operations that
 * declare bearer security (every one that needs an account) send
 * `Authorization: Bearer <token>`; with no source, or when renewal fails, the
 * request goes out anonymous and the API answers 401.
 */
function TokenBridge() {
  const { isAuthenticated, getAccessTokenSilently } = useAuth0()
  // Layout effects run before any child's data effect, so the first request
  // after sign-in already carries the token.
  useLayoutEffect(() => {
    if (!isAuthenticated) {
      client.setConfig({ auth: undefined })
      return
    }
    client.setConfig({
      auth: async () => {
        try {
          return await getAccessTokenSilently()
        } catch {
          return undefined
        }
      },
    })
    return () => {
      client.setConfig({ auth: undefined })
    }
  }, [isAuthenticated, getAccessTokenSilently])
  return null
}
