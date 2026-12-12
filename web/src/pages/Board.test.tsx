import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MeContext } from '../auth/me-context'
import { me, problem, stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { setAuth } from '../test/auth0'
import { board, meme, member } from '../test/fixtures'
import { Board } from './Board'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

function Where() {
  return <p>{`at ${useLocation().pathname}`}</p>
}

interface Server {
  board?: ReturnType<typeof board>
  members?: ReturnType<typeof member>[]
  invites?: { id: string; created_at: string; expires_at: string }[]
  memes?: unknown[]
  answer?: (r: Recorded) => Response | undefined
}

let calls: Recorded[]

function open(server: Server = {}) {
  calls = []
  const b = server.board ?? board()
  stubApi((r) => {
    calls.push(r)
    const own = server.answer?.(r)
    if (own) return own
    if (r.method === 'GET' && r.path === `/api/v1/boards/${b.id}`) return Response.json(b)
    if (r.method === 'GET' && r.path === `/api/v1/boards/${b.id}/memes`) return Response.json({ items: server.memes ?? [], next_cursor: null })
    if (r.method === 'GET' && r.path === `/api/v1/boards/${b.id}/members`) {
      return Response.json({ items: server.members ?? [member('ada', { role: 'owner' }), member('grace'), member('linus')] })
    }
    if (r.method === 'GET' && r.path === `/api/v1/boards/${b.id}/invites`) return Response.json({ items: server.invites ?? [] })
    return undefined
  })
  return render(
    <MeContext value={{ me: me({ handle: b.role === 'owner' ? 'ada' : 'grace' }), loading: false, error: null, refresh: () => undefined, update: () => undefined }}>
      <MemoryRouter initialEntries={[`/b/${b.id}`]}>
        <Routes>
          <Route path="/b/:id" element={<Board />} />
          <Route path="*" element={<Where />} />
        </Routes>
      </MemoryRouter>
    </MeContext>,
  )
}

describe('Board page', () => {
  beforeEach(() => {
    setAuth({ isAuthenticated: true })
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the name, the member count, Make a meme with the board, and the memes as a signed grid', async () => {
    const signed = '/api/v1/memes/meme0001/image?v=abc&exp=1&sig=zz'
    const { container } = open({ memes: [meme({ image: signed, board: { id: 'brd00001', name: 'Friday strips' } })] })
    expect(await screen.findByRole('heading', { level: 1, name: 'Friday strips' })).toBeInTheDocument()
    expect(screen.getByText(/3 members/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Make a meme' })).toHaveAttribute('href', '/make?board=brd00001')
    const link = await screen.findByRole('link', { name: /^Open meme by @ada/ })
    expect(link).toHaveAttribute('href', '/m/meme0001')
    const img = container.querySelector('img')
    expect(img?.getAttribute('srcset')).toContain(`${signed}&w=480 480w`)
    expect(img?.getAttribute('srcset')).toContain(`${signed}&w=960 800w`)
  })

  it('says what to do when the board has no memes', async () => {
    open()
    expect(await screen.findByText('No memes yet')).toBeInTheDocument()
  })

  it('shows not found for a board the person is not in', async () => {
    stubApi((r) => (r.path.startsWith('/api/v1/boards/') ? problem(404, 'not_found', 'x') : undefined))
    render(
      <MemoryRouter initialEntries={['/b/nope0000']}>
        <Routes>
          <Route path="/b/:id" element={<Board />} />
        </Routes>
      </MemoryRouter>,
    )
    expect(await screen.findByRole('heading', { level: 1, name: 'Page not found' })).toBeInTheDocument()
  })

  describe('as the owner', () => {
    it('opens Manage in place with invite links, members and delete', async () => {
      open()
      const manage = await screen.findByRole('button', { name: 'Manage' })
      expect(manage).toHaveAttribute('aria-expanded', 'false')
      await userEvent.click(manage)
      expect(manage).toHaveAttribute('aria-expanded', 'true')
      expect(screen.getByRole('heading', { name: 'Invite links' })).toBeInTheDocument()
      expect(await screen.findByRole('heading', { name: 'Members' })).toBeInTheDocument()
      expect(screen.getByRole('heading', { name: 'Delete board' })).toBeInTheDocument()
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })

    it('creates an invite with the chosen expiry and shows its link once', async () => {
      const user = userEvent.setup()
      open({
        answer: (r) =>
          r.method === 'POST' && r.path === '/api/v1/boards/brd00001/invites'
            ? Response.json({ id: 'inv00001', token: 'tok', url: 'https://yoububl.test/join/tok', expires_at: '2026-12-18T10:00:00Z' }, { status: 201 })
            : undefined,
      })
      await user.click(await screen.findByRole('button', { name: 'Manage' }))
      const group = screen.getByRole('radiogroup', { name: 'Expires after' })
      expect(within(group).getByRole('radio', { name: '7 days' })).toBeChecked()
      await user.click(within(group).getByRole('radio', { name: '30 days' }))
      await user.click(screen.getByRole('button', { name: 'Create link' }))
      const field = await screen.findByLabelText('New invite link')
      expect(field).toHaveValue('https://yoububl.test/join/tok')
      expect(calls.find((c) => c.method === 'POST' && c.path.endsWith('/invites'))?.body).toEqual({ expires_in_days: 30 })
      expect(screen.getByText(/shown once/)).toBeInTheDocument()
      await user.click(screen.getByRole('button', { name: 'Copy link' }))
      expect(await screen.findByRole('button', { name: 'Copied' })).toBeInTheDocument()
      // Done hides the link; it is not shown again.
      await user.click(screen.getByRole('button', { name: 'Done' }))
      expect(screen.queryByLabelText('New invite link')).not.toBeInTheDocument()
      expect(screen.queryByDisplayValue('https://yoububl.test/join/tok')).not.toBeInTheDocument()
    })

    it('lists open links with expiry and revokes one', async () => {
      open({
        invites: [{ id: 'inv00001', created_at: '2026-12-11T10:00:00Z', expires_at: '2026-12-18T10:00:00Z' }],
        answer: (r) => (r.method === 'DELETE' && r.path === '/api/v1/boards/brd00001/invites/inv00001' ? new Response(null, { status: 204 }) : undefined),
      })
      await userEvent.click(await screen.findByRole('button', { name: 'Manage' }))
      const list = await screen.findByRole('list', { name: 'Open invite links' })
      expect(list).toHaveTextContent(/Expires/)
      await userEvent.click(within(list).getByRole('button', { name: /^Revoke/ }))
      await waitFor(() => {
        expect(screen.queryByRole('list', { name: 'Open invite links' })).not.toBeInTheDocument()
      })
      expect(screen.getByText('No open links.')).toBeInTheDocument()
      expect(calls.some((c) => c.method === 'DELETE')).toBe(true)
    })

    it('says so at the invite limit', async () => {
      open({ answer: (r) => (r.method === 'POST' && r.path.endsWith('/invites') ? problem(422, 'invite_limit', 'x') : undefined) })
      await userEvent.click(await screen.findByRole('button', { name: 'Manage' }))
      await userEvent.click(screen.getByRole('button', { name: 'Create link' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('most open links allowed (20)')
    })

    it('removes a member after an inline confirm, and refreshes the count', async () => {
      open({ answer: (r) => (r.method === 'DELETE' && r.path === '/api/v1/boards/brd00001/members/grace' ? new Response(null, { status: 204 }) : undefined) })
      await userEvent.click(await screen.findByRole('button', { name: 'Manage' }))
      await userEvent.click(await screen.findByRole('button', { name: 'Remove @grace' }))
      expect(screen.getByText(/Remove @grace from Friday strips\? They lose access at once/)).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus()
      expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
      await userEvent.click(screen.getByRole('button', { name: 'Remove member' }))
      await waitFor(() => {
        expect(screen.queryByText('@grace')).not.toBeInTheDocument()
      })
      expect(screen.getByText('@linus')).toBeInTheDocument()
      // The board is asked for again so the count follows.
      await waitFor(() => {
        expect(calls.filter((c) => c.method === 'GET' && c.path === '/api/v1/boards/brd00001').length).toBeGreaterThan(1)
      })
    })

    it('offers no Remove for the owner row', async () => {
      open()
      await userEvent.click(await screen.findByRole('button', { name: 'Manage' }))
      await screen.findByText('@grace')
      expect(screen.queryByRole('button', { name: 'Remove @ada' })).not.toBeInTheDocument()
    })

    it('keeps a member when the remove confirm is cancelled', async () => {
      open()
      await userEvent.click(await screen.findByRole('button', { name: 'Manage' }))
      await userEvent.click(await screen.findByRole('button', { name: 'Remove @grace' }))
      await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
      expect(screen.getByRole('button', { name: 'Remove @grace' })).toHaveFocus()
      expect(screen.getByText('@grace')).toBeInTheDocument()
    })

    it('deletes the board after a confirm that names it, then goes to Boards', async () => {
      open({ answer: (r) => (r.method === 'DELETE' && r.path === '/api/v1/boards/brd00001' ? new Response(null, { status: 204 }) : undefined) })
      await userEvent.click(await screen.findByRole('button', { name: 'Manage' }))
      await userEvent.click(screen.getByRole('button', { name: 'Delete board' }))
      expect(screen.getByText(/Delete Friday strips\? Its memes, members and invite links are deleted for good/)).toBeInTheDocument()
      expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
      await userEvent.click(screen.getAllByRole('button', { name: 'Delete board' }).at(-1) ?? document.body)
      expect(await screen.findByText('at /boards')).toBeInTheDocument()
    })
  })

  describe('as a member', () => {
    const asMember = { board: board({ role: 'member', owner: { handle: 'ada' }, member_count: 3 }) }

    it('offers Members, not Manage, with no invite section and no Remove', async () => {
      open(asMember)
      await userEvent.click(await screen.findByRole('button', { name: 'Members' }))
      expect(await screen.findByText('@ada')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Manage' })).not.toBeInTheDocument()
      expect(screen.queryByRole('heading', { name: 'Invite links' })).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: /^Remove/ })).not.toBeInTheDocument()
      expect(screen.getByText('Owned by @ada', { exact: false })).toBeInTheDocument()
    })

    it('leaves after an inline confirm and goes to Boards', async () => {
      open({ ...asMember, answer: (r) => (r.method === 'DELETE' && r.path === '/api/v1/boards/brd00001/members/grace' ? new Response(null, { status: 204 }) : undefined) })
      await userEvent.click(await screen.findByRole('button', { name: 'Members' }))
      await userEvent.click(screen.getByRole('button', { name: 'Leave board' }))
      expect(screen.getByText(/Leave Friday strips\?/)).toBeInTheDocument()
      await userEvent.click(screen.getAllByRole('button', { name: 'Leave board' }).at(-1) ?? document.body)
      expect(await screen.findByText('at /boards')).toBeInTheDocument()
      expect(calls.find((c) => c.method === 'DELETE')?.path).toBe('/api/v1/boards/brd00001/members/grace')
    })
  })

  describe('signed image URLs', () => {
    afterEach(() => {
      vi.useRealTimers()
    })

    it('fetches the pages again, with new URLs, once when an image fails', async () => {
      let round = 0
      const { container } = open({
        answer: (r) => {
          if (r.method === 'GET' && r.path === '/api/v1/boards/brd00001/memes') {
            round += 1
            return Response.json({ items: [meme({ image: `/api/v1/memes/meme0001/image?v=abc&exp=${String(round)}&sig=zz` })], next_cursor: null })
          }
          return undefined
        },
      })
      await screen.findByRole('link', { name: /^Open meme by/ })
      expect(container.querySelector('img')?.getAttribute('src')).toContain('exp=1')
      fireEvent.error(container.querySelector('img') ?? document.body)
      await waitFor(() => {
        expect(container.querySelector('img')?.getAttribute('src')).toContain('exp=2')
      })
      fireEvent.error(container.querySelector('img') ?? document.body)
      expect(round).toBe(2)
    })

    it('fetches again when the window returns after five minutes, without a loading state', async () => {
      let round = 0
      const { container } = open({
        answer: (r) => {
          if (r.method === 'GET' && r.path === '/api/v1/boards/brd00001/memes') {
            round += 1
            return Response.json({ items: [meme({ image: `/api/v1/memes/meme0001/image?v=abc&exp=${String(round)}&sig=zz` })], next_cursor: null })
          }
          return undefined
        },
      })
      await screen.findByRole('link', { name: /^Open meme by/ })
      vi.useFakeTimers({ shouldAdvanceTime: true })
      act(() => {
        window.dispatchEvent(new Event('blur'))
      })
      vi.advanceTimersByTime(5 * 60 * 1000)
      act(() => {
        window.dispatchEvent(new Event('focus'))
      })
      await waitFor(() => {
        expect(container.querySelector('img')?.getAttribute('src')).toContain('exp=2')
      })
      expect(screen.queryByText('Loading…')).not.toBeInTheDocument()
    })
  })
})
