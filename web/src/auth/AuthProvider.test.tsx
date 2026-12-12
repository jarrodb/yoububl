import { act, render, screen } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { client } from '../client/client.gen'
import { getMe, getVersion } from '../client'
import { ConfigContext } from '../config-context'
import { me, stubApi } from '../test/api'
import * as fake from '../test/auth0'
import { AuthProvider } from './AuthProvider'
import { safeReturnTo } from './paths'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

const config = { authDomain: 'auth.example.test', authClientId: 'client-1', authAudience: 'https://example.test/api' }

function Where() {
  const { pathname, search } = useLocation()
  return <p data-testid="where">{pathname + search}</p>
}

function mount(path = '/') {
  return render(
    <ConfigContext value={config}>
      <MemoryRouter initialEntries={[path]}>
        <AuthProvider>
          <Where />
        </AuthProvider>
      </MemoryRouter>
    </ConfigContext>,
  )
}

describe('AuthProvider', () => {
  beforeEach(() => {
    fake.setAuth()
  })

  afterEach(() => {
    client.setConfig({ auth: undefined })
    vi.unstubAllGlobals()
  })

  it('configures Auth0 from runtime config with stored session and refresh tokens', () => {
    mount()
    expect(fake.providerProps).toMatchObject({
      domain: 'auth.example.test',
      clientId: 'client-1',
      cacheLocation: 'localstorage',
      useRefreshTokens: true,
      authorizationParams: { redirect_uri: window.location.origin, audience: 'https://example.test/api' },
    })
  })

  it('returns to the page the person left after sign-in', () => {
    mount('/?code=abc&state=xyz')
    const onRedirect = fake.providerProps?.onRedirectCallback as (state: unknown) => void
    act(() => {
      onRedirect({ returnTo: '/make/abc?x=1' })
    })
    expect(screen.getByTestId('where')).toHaveTextContent('/make/abc?x=1')
  })

  it('falls back to the home page for a missing or foreign target', () => {
    mount('/somewhere')
    const onRedirect = fake.providerProps?.onRedirectCallback as (state: unknown) => void
    act(() => {
      onRedirect({ returnTo: 'https://evil.example' })
    })
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/$/)
  })

  describe('token', () => {
    it('is sent on account requests while signed in', async () => {
      const auth = fake.setAuth({ isAuthenticated: true })
      const requests = stubApi((r) => (r.path === '/api/v1/me' ? Response.json(me()) : undefined))
      mount()
      await getMe()
      expect(requests[0]?.authorization).toBe('Bearer test-token')
      expect(auth.getAccessTokenSilently).toHaveBeenCalled()
    })

    it('is not sent on requests that need no account', async () => {
      fake.setAuth({ isAuthenticated: true })
      const requests = stubApi()
      mount()
      await getVersion()
      expect(requests[0]?.authorization).toBeNull()
    })

    it('is not sent when signed out', async () => {
      const auth = fake.setAuth({ isAuthenticated: false })
      const requests = stubApi((r) => (r.path === '/api/v1/me' ? new Response(null, { status: 401 }) : undefined))
      mount()
      await getMe()
      expect(requests[0]?.authorization).toBeNull()
      expect(auth.getAccessTokenSilently).not.toHaveBeenCalled()
    })

    it('goes out anonymous when renewal fails', async () => {
      fake.setAuth({ isAuthenticated: true, getAccessTokenSilently: vi.fn(() => Promise.reject(new Error('login_required'))) })
      const requests = stubApi((r) => (r.path === '/api/v1/me' ? new Response(null, { status: 401 }) : undefined))
      mount()
      await getMe()
      expect(requests[0]?.authorization).toBeNull()
    })

    it('stops after the provider unmounts', async () => {
      fake.setAuth({ isAuthenticated: true })
      const requests = stubApi((r) => (r.path === '/api/v1/me' ? Response.json(me()) : undefined))
      mount().unmount()
      await getMe()
      expect(requests[0]?.authorization).toBeNull()
    })
  })
})

describe('safeReturnTo', () => {
  it.each([
    ['/make/abc?x=1#y', '/make/abc?x=1#y'],
    ['/', '/'],
    ['//evil.example', '/'],
    ['/\\evil.example', '/'],
    ['https://evil.example', '/'],
    ['make', '/'],
    ['/welcome', '/'],
    [undefined, '/'],
    [42, '/'],
  ])('%j becomes %j', (input, expected) => {
    expect(safeReturnTo(input)).toBe(expected)
  })
})
