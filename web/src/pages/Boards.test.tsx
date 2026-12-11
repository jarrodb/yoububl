import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { problem, stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { setAuth } from '../test/auth0'
import { board } from '../test/fixtures'
import { Boards } from './Boards'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

function Where() {
  return <p>{`at ${useLocation().pathname}`}</p>
}

let calls: Recorded[]

function open(items: unknown[], answer: (r: Recorded) => Response | undefined = () => undefined) {
  calls = []
  stubApi((r) => {
    calls.push(r)
    if (r.method === 'GET' && r.path === '/api/v1/me/boards') return Response.json({ items, next_cursor: null })
    return answer(r)
  })
  return render(
    <MemoryRouter initialEntries={['/boards']}>
      <Routes>
        <Route path="/boards" element={<Boards />} />
        <Route path="*" element={<Where />} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('Boards', () => {
  beforeEach(() => {
    setAuth({ isAuthenticated: true })
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists the boards with member count and role, each linking to its page', async () => {
    open([board(), board({ id: 'brd00002', name: 'Work', role: 'member', member_count: 1 })])
    const rows = await screen.findAllByRole('link')
    expect(rows.map((r) => r.getAttribute('href'))).toEqual(['/b/brd00001', '/b/brd00002'])
    expect(rows[0]).toHaveTextContent('Friday strips')
    expect(rows[0]).toHaveTextContent('3 members')
    expect(rows[0]).toHaveTextContent('Owner')
    expect(rows[1]).toHaveTextContent('1 member')
    expect(rows[1]).toHaveTextContent('Member')
  })

  it('says what a board is when there are none, and offers New board', async () => {
    open([])
    expect(await screen.findByText('No boards yet')).toBeInTheDocument()
    expect(screen.getByText(/A board is a private group/)).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: 'New board' })).toHaveLength(1)
  })

  it('opens the create form in place, focused, and closes it on Cancel with focus back', async () => {
    open([])
    await userEvent.click(await screen.findByRole('button', { name: 'New board' }))
    const form = screen.getByRole('form', { name: 'New board' })
    expect(form).toBeInTheDocument()
    expect(screen.getByLabelText('Board name')).toHaveFocus()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByRole('form', { name: 'New board' })).not.toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'New board' })).toHaveFocus()
    })
  })

  it('creates the board with a trimmed name and opens it', async () => {
    open([board()], (r) => (r.method === 'POST' && r.path === '/api/v1/boards' ? Response.json(board({ id: 'brdNEW01', name: 'Fresh' }), { status: 201 }) : undefined))
    await userEvent.click(await screen.findByRole('button', { name: 'New board' }))
    await userEvent.type(screen.getByLabelText('Board name'), '  Fresh  ')
    await userEvent.click(screen.getByRole('button', { name: 'Create board' }))
    expect(await screen.findByText('at /b/brdNEW01')).toBeInTheDocument()
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ name: 'Fresh' })
  })

  it('refuses a blank name before asking the server', async () => {
    open([board()])
    await userEvent.click(await screen.findByRole('button', { name: 'New board' }))
    await userEvent.type(screen.getByLabelText('Board name'), '   ')
    await userEvent.click(screen.getByRole('button', { name: 'Create board' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Give the board a name.')
    expect(screen.getByLabelText('Board name')).toHaveAttribute('aria-invalid', 'true')
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it.each([
    ['bad_name', 422, /1 to 60 characters/],
    ['board_limit', 422, /most boards allowed \(20\)/],
  ])('says in words why the server refused with %s', async (code, status, words) => {
    open([board()], (r) => (r.method === 'POST' ? problem(status, code, 'raw') : undefined))
    await userEvent.click(await screen.findByRole('button', { name: 'New board' }))
    await userEvent.type(screen.getByLabelText('Board name'), 'Fresh')
    await userEvent.click(screen.getByRole('button', { name: 'Create board' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(words)
    expect(screen.getByRole('button', { name: 'Create board' })).toBeEnabled()
  })

  it('says so when the list does not load', async () => {
    stubApi((r) => (r.path === '/api/v1/me/boards' ? problem(500, 'internal', 'x') : undefined))
    render(
      <MemoryRouter>
        <Boards />
      </MemoryRouter>,
    )
    expect(await screen.findByText('Your boards did not load')).toBeInTheDocument()
  })
})
