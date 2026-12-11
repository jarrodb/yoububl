import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { InvitePreview } from '../api/boards'
import { problem, stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { setAuth } from '../test/auth0'
import type { FakeAuth } from '../test/auth0'
import { board } from '../test/fixtures'
import { Join } from './Join'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

function Where() {
  return <p>{`at ${useLocation().pathname}`}</p>
}

const preview = (over: Partial<InvitePreview> = {}): InvitePreview => ({
  board: { name: 'Friday strips', owner_handle: 'ada', member_count: 3 },
  expires_at: '2026-12-18T10:00:00Z',
  member: false,
  ...over,
})

let calls: Recorded[]
let auth: FakeAuth

function open(answers: { preview?: Response; join?: Response } = {}) {
  calls = []
  stubApi((r) => {
    calls.push(r)
    if (r.method === 'GET' && r.path === '/api/v1/invites/tok22') return answers.preview ?? Response.json(preview())
    if (r.method === 'POST' && r.path === '/api/v1/invites/tok22/join') return answers.join ?? Response.json(board({ id: 'brd00001' }))
    return undefined
  })
  return render(
    <MemoryRouter initialEntries={['/join/tok22']}>
      <Routes>
        <Route path="/join/:token" element={<Join />} />
        <Route path="*" element={<Where />} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('Join', () => {
  beforeEach(() => {
    auth = setAuth()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('signed out: names the board, its owner and size, and Join starts sign-in that returns here', async () => {
    open()
    expect(await screen.findByRole('heading', { level: 1, name: 'Friday strips' })).toBeInTheDocument()
    expect(screen.getByText(/Owned by @ada/)).toBeInTheDocument()
    expect(screen.getByText(/3 members/)).toBeInTheDocument()
    expect(screen.getByText(/works until/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Join board' }))
    expect(auth.loginWithRedirect).toHaveBeenCalledWith({ appState: { returnTo: '/join/tok22' } })
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it('signed in: Join board joins and opens the board', async () => {
    auth = setAuth({ isAuthenticated: true })
    open()
    await userEvent.click(await screen.findByRole('button', { name: 'Join board' }))
    expect(await screen.findByText('at /b/brd00001')).toBeInTheDocument()
    expect(auth.loginWithRedirect).not.toHaveBeenCalled()
  })

  it('an existing member gets a plain link to the board, and no join call is made', async () => {
    auth = setAuth({ isAuthenticated: true })
    open({ preview: Response.json({ ...preview({ member: true }), board: { ...preview().board, id: 'brd00001' } }) })
    expect(await screen.findByText('You are already a member of this board.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Join board' })).not.toBeInTheDocument()
    const openLink = screen.getByRole('link', { name: 'Open board' })
    expect(openLink).toHaveAttribute('href', '/b/brd00001')
    await userEvent.click(openLink)
    expect(await screen.findByText('at /b/brd00001')).toBeInTheDocument()
    // A suspended member or an owner without a handle would be refused by join: it is never called.
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it('links a member to the list of boards when the preview names no board address', async () => {
    auth = setAuth({ isAuthenticated: true })
    open({ preview: Response.json(preview({ member: true })) })
    expect(await screen.findByRole('link', { name: 'Open board' })).toHaveAttribute('href', '/boards')
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it('waits for sign-in to settle before asking, so the member flag is right', () => {
    auth = setAuth({ isLoading: true })
    open()
    expect(screen.getByRole('status')).toHaveTextContent('Loading invite')
    expect(calls.filter((c) => c.path === '/api/v1/invites/tok22')).toHaveLength(0)
  })

  it.each([
    ['expired, revoked or unknown', problem(404, 'invite_gone', 'x')],
    ['malformed', problem(400, 'bad_request', 'x')],
  ])('shows the gone page for an invite that is %s', async (_name, preview404) => {
    open({ preview: preview404 })
    expect(await screen.findByText('Invite not available')).toBeInTheDocument()
    expect(screen.getByText('This invite expired or was revoked. Ask the board owner for a new link.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Join board' })).not.toBeInTheDocument()
  })

  it('shows the gone page when the invite is revoked between the preview and Join', async () => {
    auth = setAuth({ isAuthenticated: true })
    open({ join: problem(404, 'invite_gone', 'x') })
    await userEvent.click(await screen.findByRole('button', { name: 'Join board' }))
    expect(await screen.findByText('Invite not available')).toBeInTheDocument()
  })

  it('says a full board is full and keeps Join available', async () => {
    auth = setAuth({ isAuthenticated: true })
    open({ join: problem(409, 'board_full', 'x') })
    await userEvent.click(await screen.findByRole('button', { name: 'Join board' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('This board is full.')
    expect(screen.getByRole('button', { name: 'Join board' })).toBeEnabled()
  })

  it('says so when the server cannot be reached for the preview', async () => {
    open({ preview: problem(500, 'internal', 'x') })
    expect(await screen.findByText('The invite did not load')).toBeInTheDocument()
  })
})
