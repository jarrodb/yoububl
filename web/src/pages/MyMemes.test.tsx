import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { MemeDetail } from '../api/saved'
import { problem, stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { setAuth } from '../test/auth0'
import { MyMemes } from './MyMemes'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

function meme(id: string, over: Partial<MemeDetail> = {}): MemeDetail {
  return {
    id,
    image: `/api/v1/memes/${id}/image?v=abc`,
    width: 800,
    height: 600,
    source: { id: 'Pnl_0001', title: 'Mutt and Jeff', artist: 'Bud Fisher', circa_year: 1924, source_url: '' },
    content: { version: 2, areas: [], added: [] },
    author: { handle: 'ada' },
    parent_id: null,
    featured: false,
    available: true,
    mine: true,
    status: 'published',
    hidden_reason: null,
    created_at: '2026-12-10T10:00:00Z',
    ...over,
  }
}

let calls: Recorded[]

function open(pages: Record<string, { items: MemeDetail[]; next_cursor: string | null }>, extra: (r: Recorded) => Response | undefined = () => undefined) {
  calls = []
  stubApi((r) => {
    calls.push(r)
    if (r.method === 'GET' && r.path === '/api/v1/me/memes') return Response.json(pages.first)
    return extra(r)
  })
  return render(
    <MemoryRouter>
      <MyMemes />
    </MemoryRouter>,
  )
}

describe('MyMemes', () => {
  beforeEach(() => {
    setAuth({ isAuthenticated: true })
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists memes in the order the server sent, each linking to its page', async () => {
    const { container } = open({ first: { items: [meme('memeAAAA'), meme('memeBBBB')], next_cursor: null } })
    const links = await screen.findAllByRole('link', { name: /^Open meme from Mutt and Jeff/ })
    expect(links.map((l) => l.getAttribute('href'))).toEqual(['/m/memeAAAA', '/m/memeBBBB'])
    expect(container.querySelector('img')?.getAttribute('srcset')).toContain('&w=480 480w')
    expect(screen.getByRole('heading', { level: 1, name: 'My memes' })).toBeInTheDocument()
  })

  it('teaches what the page is for when there are no memes', async () => {
    open({ first: { items: [], next_cursor: null } })
    expect(await screen.findByText('No memes yet')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Pick a panel' })).toHaveAttribute('href', '/make')
  })

  it('shows the status and reason of hidden and removed memes', async () => {
    open({
      first: {
        items: [
          meme('memeAAAA', { status: 'hidden', hidden_reason: 'reports', available: false }),
          meme('memeBBBB', { status: 'removed', hidden_reason: 'A moderator removed it.', available: false }),
        ],
        next_cursor: null,
      },
    })
    expect(await screen.findByText('Hidden. Reported by other people. A moderator will review it.')).toBeInTheDocument()
    expect(screen.getByText('Removed. A moderator removed it.')).toBeInTheDocument()
    // Their images are not served, so the list shows a placeholder.
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
    // An author can delete a meme in any status.
    expect(screen.getAllByRole('button', { name: /^Delete meme from/ })).toHaveLength(2)
  })

  it('shows a placeholder and the reason for a published meme whose panel was withdrawn', async () => {
    open({ first: { items: [meme('memeAAAA', { available: false })], next_cursor: null } })
    expect(await screen.findByText('The panel this meme was made from is no longer available.')).toBeInTheDocument()
    expect(screen.getByText('Unavailable')).toBeInTheDocument()
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
    // The link and Delete stay: the author can open it and clear it out.
    expect(screen.getByRole('link', { name: /^Open meme from/ })).toHaveAttribute('href', '/m/memeAAAA')
    expect(screen.getByRole('button', { name: /^Delete meme from/ })).toBeInTheDocument()
  })

  it('deletes with an inline confirm and drops the meme from the list', async () => {
    open({ first: { items: [meme('memeAAAA'), meme('memeBBBB')], next_cursor: null } }, (r) =>
      r.method === 'DELETE' ? new Response(null, { status: 204 }) : undefined,
    )
    const items = await screen.findAllByRole('listitem')
    await userEvent.click(within(items[0] ?? document.body).getByRole('button', { name: /^Delete meme from Mutt and Jeff/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Delete meme' }))
    await waitFor(() => {
      expect(screen.getAllByRole('listitem')).toHaveLength(1)
    })
    expect(calls.find((c) => c.method === 'DELETE')?.path).toBe('/api/v1/memes/memeAAAA')
    expect(screen.getByRole('link', { name: /^Open meme from/ })).toHaveAttribute('href', '/m/memeBBBB')
  })

  it('keeps the meme and says so when the delete fails', async () => {
    open({ first: { items: [meme('memeAAAA')], next_cursor: null } }, (r) => (r.method === 'DELETE' ? problem(500, 'internal', 'x') : undefined))
    await userEvent.click(await screen.findByRole('button', { name: /^Delete meme from/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Delete meme' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('could not be deleted')
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
  })

  it('loads the next page from the More button', async () => {
    calls = []
    stubApi((r) => {
      calls.push(r)
      if (r.path !== '/api/v1/me/memes') return undefined
      return calls.filter((c) => c.path === r.path).length === 1
        ? Response.json({ items: [meme('memeAAAA')], next_cursor: 'c2' })
        : Response.json({ items: [meme('memeBBBB')], next_cursor: null })
    })
    render(
      <MemoryRouter>
        <MyMemes />
      </MemoryRouter>,
    )
    await userEvent.click(await screen.findByRole('button', { name: 'More' }))
    await waitFor(() => {
      expect(screen.getAllByRole('listitem')).toHaveLength(2)
    })
    expect(screen.queryByRole('button', { name: 'More' })).not.toBeInTheDocument()
  })

  it('says so when the list does not load', async () => {
    stubApi((r) => (r.path === '/api/v1/me/memes' ? problem(500, 'internal', 'x') : undefined))
    render(
      <MemoryRouter>
        <MyMemes />
      </MemoryRouter>,
    )
    expect(await screen.findByText('Your memes did not load')).toBeInTheDocument()
  })
})
