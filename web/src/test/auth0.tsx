// A stand-in for @auth0/auth0-react. A test file mounts it with
//   vi.mock('@auth0/auth0-react', () => import('../test/auth0'))
// and sets the session per test with setAuth().
import { vi } from 'vitest'
import type { ReactNode } from 'react'

export interface FakeAuth {
  isLoading: boolean
  isAuthenticated: boolean
  loginWithRedirect: ReturnType<typeof vi.fn>
  logout: ReturnType<typeof vi.fn>
  getAccessTokenSilently: ReturnType<typeof vi.fn>
}

function fresh(): FakeAuth {
  return {
    isLoading: false,
    isAuthenticated: false,
    loginWithRedirect: vi.fn(() => Promise.resolve()),
    logout: vi.fn(() => Promise.resolve()),
    getAccessTokenSilently: vi.fn(() => Promise.resolve('test-token')),
  }
}

let state = fresh()
export let providerProps: Record<string, unknown> | undefined

/** Starts a test from a signed-out session, then applies the overrides. */
export function setAuth(overrides: Partial<FakeAuth> = {}): FakeAuth {
  state = { ...fresh(), ...overrides }
  providerProps = undefined
  return state
}

export function useAuth0(): FakeAuth {
  return state
}

export function Auth0Provider({ children, ...props }: { children: ReactNode } & Record<string, unknown>) {
  providerProps = props
  return children
}
