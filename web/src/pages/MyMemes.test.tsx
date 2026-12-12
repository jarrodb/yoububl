import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { MemeDetail, MyMeme } from '../api/saved'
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
    image_available: true,
    board: null,
    likes: 0,
    liked: false,
    submission: null,
    moderation: null,
    mine: true,
    status: 'published',
    hidden_reason: null,
    created_at: '2026-12-10T10:00:00Z',
    ...over,
  }
}

let calls: Recorded[]

function open(pages: Record<string, { items: MyMeme[]; next_cursor: string | null }>, extra: (r: Recorded) => Response | undefined = () => undefined) {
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
    open({ first: { items: [meme('memeAAAA', { available: false, image_available: false })], next_cursor: null } })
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

  describe('board memes', () => {
    it('shows the board name, linked, on a board meme', async () => {
      open({ first: { items: [meme('memeAAAA', { board: { id: 'brd00001', name: 'Friday strips' } })], next_cursor: null } })
      const line = await screen.findByText('Friday strips')
      expect(line.closest('a')).toHaveAttribute('href', '/b/brd00001')
    })

    it('shows a restricted item with the board, the status and Delete only', async () => {
      open({
        first: {
          items: [{ id: 'memeRRRR', status: 'hidden', created_at: '2026-12-10T10:00:00Z', board: { id: 'brd00001', name: 'Friday strips' }, restricted: true }],
          next_cursor: null,
        },
      })
      expect(await screen.findByText(/Hidden\. You are no longer a member of Friday strips, so you cannot open this meme/)).toBeInTheDocument()
      expect(screen.queryByRole('img')).not.toBeInTheDocument()
      // Nothing to open: no link to the meme, none to the board.
      expect(screen.queryByRole('link', { name: /Open meme/ })).not.toBeInTheDocument()
      expect(screen.queryByRole('link', { name: /Friday strips/ })).not.toBeInTheDocument()
      expect(screen.getByRole('button', { name: /^Delete meme in Friday strips/ })).toBeInTheDocument()
    })

    it('deletes a restricted item with the same inline confirm', async () => {
      open(
        {
          first: {
            items: [{ id: 'memeRRRR', status: 'published', created_at: '2026-12-10T10:00:00Z', board: { id: 'brd00001', name: 'Friday strips' }, restricted: true }],
            next_cursor: null,
          },
        },
        (r) => (r.method === 'DELETE' ? new Response(null, { status: 204 }) : undefined),
      )
      await userEvent.click(await screen.findByRole('button', { name: /^Delete meme in/ }))
      await userEvent.click(screen.getByRole('button', { name: 'Delete meme' }))
      await waitFor(() => {
        expect(screen.queryByRole('listitem')).not.toBeInTheDocument()
      })
      expect(calls.find((c) => c.method === 'DELETE')?.path).toBe('/api/v1/memes/memeRRRR')
    })

    it('asks for the list again once when a board meme image fails', async () => {
      const { container } = open({
        first: {
          items: [meme('memeAAAA', { board: { id: 'brd00001', name: 'Friday strips' }, image: '/api/v1/memes/memeAAAA/image?v=abc&exp=1&sig=zz' })],
          next_cursor: null,
        },
      })
      await screen.findByText('Friday strips')
      const lists = () => calls.filter((c) => c.method === 'GET' && c.path === '/api/v1/me/memes').length
      expect(lists()).toBe(1)
      const img = container.querySelector('img')
      expect(img).not.toBeNull()
      fireEvent.error(img ?? document.body)
      await waitFor(() => {
        expect(lists()).toBe(2)
      })
      fireEvent.error(img ?? document.body)
      expect(lists()).toBe(2)
    })
  })

  describe('Funnies state', () => {
    it.each([
      [{ status: 'pending', reason: null, created_at: 'x' }, 'In review for Funnies'],
      [{ status: 'approved', reason: null, created_at: 'x' }, 'In Funnies'],
      [{ status: 'rejected', reason: 'A repost.', created_at: 'x' }, 'Not accepted for Funnies: A repost.'],
    ] as const)('shows %j as "%s" on the item', async (submission, words) => {
      open({ first: { items: [meme('memeAAAA', { submission })], next_cursor: null } })
      expect(await screen.findByText(words)).toBeInTheDocument()
    })

    it('shows In Funnies for a featured meme with no submission record', async () => {
      open({ first: { items: [meme('memeAAAA', { featured: true })], next_cursor: null } })
      expect(await screen.findByText('In Funnies')).toBeInTheDocument()
    })

    it('shows nothing about Funnies on an item that has no submission', async () => {
      open({ first: { items: [meme('memeAAAA')], next_cursor: null } })
      await screen.findByRole('list')
      expect(screen.queryByText(/Funnies/)).not.toBeInTheDocument()
    })
  })

  it('shows the image of a hidden meme when the server signed one for its author', async () => {
    const { container } = open({
      first: {
        items: [meme('memeAAAA', { status: 'hidden', available: false, hidden_reason: 'reports', image: '/api/v1/memes/memeAAAA/image?v=abc&exp=1&sig=zz' })],
        next_cursor: null,
      },
    })
    await screen.findByText(/^Hidden\./)
    expect(container.querySelector('img')?.getAttribute('src')).toContain('&sig=zz')
  })
})
