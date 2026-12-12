import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import type { InitialEntry } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from '../App'
import { me, problem, stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { setAuth } from '../test/auth0'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

function renderAt(entry: InitialEntry) {
  return render(
    <MemoryRouter initialEntries={[entry]}>
      <App />
    </MemoryRouter>,
  )
}

const noHandle = Response.json(me({ handle: null }))
const isPut = (r: Recorded) => r.method === 'PUT'

describe('Welcome', () => {
  beforeEach(() => {
    setAuth({ isAuthenticated: true })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends an account with no handle to the form from any page', async () => {
    stubApi((r) => (r.path === '/api/v1/me' ? noHandle.clone() : undefined))
    renderAt('/make')
    expect(await screen.findByRole('heading', { level: 1, name: 'Pick a handle' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { level: 1, name: 'Make' })).not.toBeInTheDocument()
  })

  it('does not hold an account that already has a handle', async () => {
    stubApi((r) => (r.path === '/api/v1/me' ? Response.json(me()) : undefined))
    renderAt('/welcome')
    expect(await screen.findByRole('heading', { level: 1, name: 'Funnies' })).toBeInTheDocument()
  })

  it('does not hold a suspended account that has no handle', async () => {
    stubApi((r) => (r.path === '/api/v1/me' ? Response.json(me({ handle: null, status: 'suspended' })) : undefined))
    renderAt('/make')
    expect(await screen.findByRole('heading', { level: 1, name: 'Make' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Your account is suspended')
  })

  it('lowercases as the person types', async () => {
    stubApi((r) => (r.path === '/api/v1/me' ? noHandle.clone() : undefined))
    renderAt('/welcome')
    const field = await screen.findByLabelText('Handle')
    await userEvent.type(field, 'Ada_Lovelace')
    expect(field).toHaveValue('ada_lovelace')
  })

  it.each([
    ['', 'Enter a handle.'],
    ['ab', 'Use at least 3 characters.'],
    ['a'.repeat(21), 'Use 20 characters or fewer.'],
    ['no spaces', 'Use a to z, 0 to 9, and underscore only.'],
    ['dash-ed', 'Use a to z, 0 to 9, and underscore only.'],
  ])('refuses %j without calling the API', async (typed, message) => {
    const requests = stubApi((r) => (r.path === '/api/v1/me' ? noHandle.clone() : undefined))
    renderAt('/welcome')
    const field = await screen.findByLabelText('Handle')
    if (typed) await userEvent.type(field, typed)
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(screen.getByRole('alert')).toHaveTextContent(message)
    expect(field).toHaveAttribute('aria-invalid', 'true')
    expect(field).toHaveFocus()
    expect(requests.some(isPut)).toBe(false)
  })

  it('shows the API detail under the field on 409', async () => {
    stubApi((r) => {
      if (r.path === '/api/v1/me' && r.method === 'GET') return noHandle.clone()
      if (isPut(r)) return problem(409, 'handle_taken', 'The handle ada is taken.')
    })
    renderAt('/welcome')
    await userEvent.type(await screen.findByLabelText('Handle'), 'ada')
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('The handle ada is taken.')
    expect(screen.getByLabelText('Handle')).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByRole('heading', { level: 1, name: 'Pick a handle' })).toBeInTheDocument()
  })

  it('shows a reserved name refusal that comes back as 400', async () => {
    stubApi((r) => {
      if (r.path === '/api/v1/me' && r.method === 'GET') return noHandle.clone()
      if (isPut(r)) return problem(400, 'invalid_handle', 'admin is not available.')
    })
    renderAt('/welcome')
    await userEvent.type(await screen.findByLabelText('Handle'), 'admin')
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('admin is not available.')
  })

  it('saves the handle and goes back to the page the person came from', async () => {
    const requests = stubApi((r) => {
      if (r.path === '/api/v1/me' && r.method === 'GET') return noHandle.clone()
      if (isPut(r)) return Response.json(me({ handle: 'ada' }))
    })
    renderAt('/make')
    await userEvent.type(await screen.findByLabelText('Handle'), 'Ada')
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))

    expect(await screen.findByRole('heading', { level: 1, name: 'Make' })).toBeInTheDocument()
    expect(requests.find(isPut)).toMatchObject({ path: '/api/v1/me/handle', body: { handle: 'ada' } })
    expect(within(screen.getByRole('banner')).getByRole('button', { name: /ada/ })).toBeInTheDocument()
  })

  it('goes to the home page when there is nowhere to return to', async () => {
    stubApi((r) => {
      if (r.path === '/api/v1/me' && r.method === 'GET') return noHandle.clone()
      if (isPut(r)) return Response.json(me())
    })
    renderAt('/welcome')
    await userEvent.type(await screen.findByLabelText('Handle'), 'ada')
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(await screen.findByRole('heading', { level: 1, name: 'Funnies' })).toBeInTheDocument()
  })

  it('ignores a return target that leaves the site', async () => {
    stubApi((r) => {
      if (r.path === '/api/v1/me' && r.method === 'GET') return noHandle.clone()
      if (isPut(r)) return Response.json(me())
    })
    renderAt({ pathname: '/welcome', state: { returnTo: '//evil.example' } })
    await userEvent.type(await screen.findByLabelText('Handle'), 'ada')
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(await screen.findByRole('heading', { level: 1, name: 'Funnies' })).toBeInTheDocument()
  })

  it('offers another try when the account cannot load', async () => {
    let attempts = 0
    stubApi((r) => {
      if (r.path !== '/api/v1/me') return undefined
      return ++attempts === 1 ? problem(500, 'internal', 'Something broke.') : Response.json(me({ handle: null }))
    })
    renderAt('/welcome')
    expect(await screen.findByRole('alert')).toHaveTextContent('Something broke.')
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByLabelText('Handle')).toBeInTheDocument()
  })
})
