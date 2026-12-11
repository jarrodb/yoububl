import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { stubApi } from '../test/api'
import { setAuth } from '../test/auth0'
import { board } from '../test/fixtures'
import { Make } from './Make'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

const panel = {
  id: 'pnl00001',
  title: 'Mutt and Jeff',
  artist: 'Bud Fisher',
  circa_year: 1922,
  rights: 'public_domain',
  license: null,
  source_url: '',
  width: 640,
  height: 480,
  image: '/api/v1/sources/pnl00001/image',
  thumb: '/api/v1/sources/pnl00001/thumb',
  areas: [],
}

function open(path: string) {
  stubApi((r) => {
    if (r.path === '/api/v1/sources') return Response.json({ items: [panel], next_cursor: null })
    if (r.path === '/api/v1/boards/brd00001') return Response.json(board())
    return undefined
  })
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Make />
    </MemoryRouter>,
  )
}

describe('Make with ?board=', () => {
  beforeEach(() => {
    setAuth({ isAuthenticated: true })
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('carries the board into each panel link and says where the meme will save', async () => {
    open('/make?board=brd00001')
    expect(await screen.findByRole('link', { name: /Mutt and Jeff/ })).toHaveAttribute('href', '/make/pnl00001?board=brd00001')
    expect(await screen.findByText('Pick a panel. The meme will save to Friday strips.')).toBeInTheDocument()
  })

  it('links plainly without a board', async () => {
    open('/make')
    expect(await screen.findByRole('link', { name: /Mutt and Jeff/ })).toHaveAttribute('href', '/make/pnl00001')
    expect(screen.getByText('Pick a panel, then type into its bubbles.')).toBeInTheDocument()
  })

  it('still carries the board when signed out, without asking for it', async () => {
    setAuth()
    open('/make?board=brd00001')
    expect(await screen.findByRole('link', { name: /Mutt and Jeff/ })).toHaveAttribute('href', '/make/pnl00001?board=brd00001')
    expect(screen.getByText('Pick a panel, then type into its bubbles.')).toBeInTheDocument()
  })
})
