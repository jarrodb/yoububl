import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { me, stubApi } from './test/api'
import { setAuth } from './test/auth0'
import type { FakeAuth } from './test/auth0'

vi.mock('@auth0/auth0-react', () => import('./test/auth0'))

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>,
  )
}

let auth: FakeAuth

describe('App shell', () => {
  beforeEach(() => {
    auth = setAuth()
    stubApi()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('renders the header with the wordmark, nav, and sign in', () => {
    renderAt('/')
    const header = screen.getByRole('banner')
    expect(within(header).getByRole('img', { name: 'yoububl' })).toBeInTheDocument()
    const nav = within(header).getByRole('navigation', { name: 'Primary' })
    expect(within(nav).getByRole('link', { name: 'Funnies' })).toHaveAttribute('aria-current', 'page')
    expect(within(nav).getByRole('link', { name: 'Make' })).not.toHaveAttribute('aria-current')
    expect(within(nav).getByRole('link', { name: 'Upload' })).not.toHaveAttribute('aria-current')
    expect(within(header).getByRole('button', { name: 'Sign in' })).toBeEnabled()
  })

  it.each([
    ['/', 'Funnies'],
    ['/make', 'Make one'],
    ['/make/Pnl_0001', 'Make one'],
    ['/boards', 'Boards'],
    ['/b/Brd_0001', 'Boards'],
  ])('marks the current tab in the phone tab bar at %s', (path, current) => {
    renderAt(path)
    const tabs = screen.getByRole('navigation', { name: 'Tabs' })
    for (const name of ['Funnies', 'Make one', 'Boards']) {
      const link = within(tabs).getByRole('link', { name })
      if (name === current) expect(link).toHaveAttribute('aria-current', 'page')
      else expect(link).not.toHaveAttribute('aria-current')
    }
  })

  it('signs in and comes back to the current page', async () => {
    renderAt('/make')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(auth.loginWithRedirect).toHaveBeenCalledWith({ appState: { returnTo: '/make' } })
  })

  it('keeps the space for the account button while the session is checked', () => {
    setAuth({ isLoading: true })
    renderAt('/')
    expect(screen.queryByRole('button', { name: 'Sign in' })).not.toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 1, name: 'Funnies' })).toBeInTheDocument()
  })

  it.each(['/account', '/welcome'])('sends a signed-out visitor from %s to sign-in and back', async (path) => {
    renderAt(path)
    await vi.waitFor(() => {
      expect(auth.loginWithRedirect).toHaveBeenCalledWith({ appState: { returnTo: path } })
    })
    expect(auth.loginWithRedirect).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('heading', { level: 1, name: /Account|Pick a handle/ })).not.toBeInTheDocument()
  })

  it('leaves the builder routes open without sign-in', () => {
    renderAt('/make')
    expect(screen.getByRole('heading', { level: 1, name: 'Make' })).toBeInTheDocument()
    expect(auth.loginWithRedirect).not.toHaveBeenCalled()
  })

  it('shows the account menu with the handle once signed in', async () => {
    setAuth({ isAuthenticated: true })
    stubApi((r) => (r.path === '/api/v1/me' ? Response.json(me()) : undefined))
    renderAt('/')
    const header = screen.getByRole('banner')
    expect(await within(header).findByRole('button', { name: 'ada' })).toHaveAttribute('aria-haspopup', 'menu')
    expect(within(header).queryByRole('button', { name: 'Sign in' })).not.toBeInTheDocument()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('says so under the top bar when the account is suspended', async () => {
    setAuth({ isAuthenticated: true })
    stubApi((r) => (r.path === '/api/v1/me' ? Response.json(me({ status: 'suspended' })) : undefined))
    renderAt('/')
    expect(await screen.findByRole('status')).toHaveTextContent('Your account is suspended.')
  })

  it.each([
    ['/', 'Funnies'],
    ['/make', 'Make'],
    ['/upload', 'Upload'],
    ['/nope', 'Page not found'],
  ])('routes %s to the %s page', (path, heading) => {
    renderAt(path)
    expect(screen.getByRole('heading', { level: 1, name: heading })).toBeInTheDocument()
  })

  it('navigates with the nav links', async () => {
    renderAt('/')
    await userEvent.click(screen.getByRole('link', { name: 'Make' }))
    expect(screen.getByRole('heading', { level: 1, name: 'Make' })).toBeInTheDocument()
    expect(document.title).toBe('Make | yoububl')
  })

  it('shows the tagline, not build versions, in the footer', () => {
    renderAt('/')
    const footer = screen.getByRole('contentinfo')
    expect(within(footer).getByText('Old comics, new jokes. Every panel is public domain.')).toBeInTheDocument()
    expect(within(footer).queryByText(/renderer|API/)).not.toBeInTheDocument()
  })
})
