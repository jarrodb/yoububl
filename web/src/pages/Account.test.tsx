import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from '../App'
import type { Me } from '../client'
import { me, problem, stubApi } from '../test/api'
import { setAuth } from '../test/auth0'
import type { FakeAuth } from '../test/auth0'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

let auth: FakeAuth

function renderAccount(account: Me, extra: Parameters<typeof stubApi>[0] = () => undefined) {
  const requests = stubApi((r) => (r.path === '/api/v1/me' && r.method === 'GET' ? Response.json(account) : extra(r)))
  render(
    <MemoryRouter initialEntries={['/account']}>
      <App />
    </MemoryRouter>,
  )
  return requests
}

const DAY = 24 * 60 * 60 * 1000

describe('Account', () => {
  beforeEach(() => {
    auth = setAuth({ isAuthenticated: true })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the handle and leaves out the role for a plain user', async () => {
    renderAccount(me())
    expect(await screen.findByRole('heading', { level: 1, name: 'Account' })).toBeInTheDocument()
    expect(await screen.findByText('Handle', { selector: 'dt' })).toBeInTheDocument()
    expect(screen.getByText('ada', { selector: 'dd' })).toBeInTheDocument()
    expect(screen.queryByText('Role')).not.toBeInTheDocument()
    expect(screen.getByLabelText('New handle')).toBeEnabled()
  })

  it('shows the role for a moderator', async () => {
    renderAccount(me({ role: 'moderator' }))
    expect(await screen.findByText('Moderator', { selector: 'dd' })).toBeInTheDocument()
  })

  it('locks the change form and says when it opens again', async () => {
    const until = new Date(Date.now() + 10 * DAY).toISOString()
    renderAccount(me({ handle_changeable_at: until }))
    const field = await screen.findByLabelText('New handle')
    expect(field).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Change handle' })).toBeDisabled()
    const date = new Date(until).toLocaleDateString(undefined, { dateStyle: 'medium' })
    expect(screen.getByText(`You can change your handle again on ${date}.`)).toBeInTheDocument()
  })

  it('treats a changeable time in the past as open', async () => {
    renderAccount(me({ handle_changeable_at: new Date(Date.now() - DAY).toISOString() }))
    expect(await screen.findByLabelText('New handle')).toBeEnabled()
  })

  it('changes the handle and then shows the new cooldown', async () => {
    const until = new Date(Date.now() + 30 * DAY).toISOString()
    const requests = renderAccount(me(), (r) =>
      r.method === 'PUT' ? Response.json(me({ handle: 'grace', handle_changeable_at: until })) : undefined,
    )
    const field = await screen.findByLabelText('New handle')
    await userEvent.clear(field)
    await userEvent.type(field, 'Grace')
    await userEvent.click(screen.getByRole('button', { name: 'Change handle' }))

    expect(await screen.findByText('grace', { selector: 'dd' })).toBeInTheDocument()
    expect(requests.find((r) => r.method === 'PUT')?.body).toEqual({ handle: 'grace' })
    expect(screen.getByLabelText('New handle')).toBeDisabled()
  })

  it('shows the cooldown refusal from the API', async () => {
    renderAccount(me(), (r) =>
      r.method === 'PUT' ? problem(409, 'handle_cooldown', 'You can change your handle on Jan 9, 2027.') : undefined,
    )
    const field = await screen.findByLabelText('New handle')
    await userEvent.clear(field)
    await userEvent.type(field, 'grace')
    await userEvent.click(screen.getByRole('button', { name: 'Change handle' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('You can change your handle on Jan 9, 2027.')
  })

  describe('delete', () => {
    it('stays out of the way until asked, and Cancel puts it away', async () => {
      renderAccount(me())
      await userEvent.click(await screen.findByRole('button', { name: 'Delete account' }))
      expect(screen.getByLabelText(/Type .*ada.* to confirm/)).toHaveFocus()
      await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
      expect(screen.queryByLabelText(/to confirm/)).not.toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Delete account' })).toHaveFocus()
    })

    it('keeps the confirm button off until the handle is typed', async () => {
      const requests = renderAccount(me())
      await userEvent.click(await screen.findByRole('button', { name: 'Delete account' }))
      const confirm = screen.getByRole('button', { name: 'Delete account' })
      expect(confirm).toBeDisabled()
      const field = screen.getByLabelText(/to confirm/)
      await userEvent.type(field, 'ad')
      expect(confirm).toBeDisabled()
      await userEvent.type(field, 'x')
      expect(confirm).toBeDisabled()
      await userEvent.clear(field)
      await userEvent.type(field, 'ADA')
      expect(confirm).toBeEnabled()
      expect(requests.some((r) => r.method === 'DELETE')).toBe(false)
    })

    it('deletes the account and signs out', async () => {
      const requests = renderAccount(me(), (r) => (r.method === 'DELETE' ? new Response(null, { status: 204 }) : undefined))
      await userEvent.click(await screen.findByRole('button', { name: 'Delete account' }))
      await userEvent.type(screen.getByLabelText(/to confirm/), 'ada')
      await userEvent.click(screen.getByRole('button', { name: 'Delete account' }))

      await vi.waitFor(() => {
        expect(auth.logout).toHaveBeenCalledWith({ logoutParams: { returnTo: window.location.origin } })
      })
      expect(requests.filter((r) => r.method === 'DELETE')).toHaveLength(1)
    })

    it('stays signed in and says why when the delete fails', async () => {
      renderAccount(me(), (r) => (r.method === 'DELETE' ? problem(500, 'internal', 'Could not delete.') : undefined))
      await userEvent.click(await screen.findByRole('button', { name: 'Delete account' }))
      await userEvent.type(screen.getByLabelText(/to confirm/), 'ada')
      await userEvent.click(screen.getByRole('button', { name: 'Delete account' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('Could not delete.')
      expect(auth.logout).not.toHaveBeenCalled()
    })
  })
})
