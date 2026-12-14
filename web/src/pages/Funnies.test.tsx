import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setAuth } from '../test/auth0'
import type { FakeAuth } from '../test/auth0'
import { Funnies } from './Funnies'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

function route(handlers: Record<string, unknown>) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: Request) => Promise.resolve(Response.json(handlers[new URL(input.url).pathname] ?? { items: [] }))),
  )
}

function renderFunnies() {
  return render(
    <MemoryRouter>
      <Funnies />
    </MemoryRouter>,
  )
}

let auth: FakeAuth

describe('Funnies', () => {
  beforeEach(() => {
    auth = setAuth()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows memes with a link to make your own from the same panel', async () => {
    route({
      '/api/v1/memes': {
        items: [
          {
            id: 'Meme0001',
            image: '/api/v1/memes/Meme0001/image?v=abc',
            width: 400,
            height: 300,
            likes: 4,
            liked: false,
            source: { id: 'Pnl_0001', title: 'Mutt and Jeff', artist: 'Bud Fisher', circa_year: 1924, source_url: '' },
          },
        ],
        next_cursor: null,
      },
    })
    const { container } = renderFunnies()
    expect(await screen.findByRole('link', { name: 'Make your own' })).toHaveAttribute('href', '/make/Pnl_0001')
    expect(screen.getByText('Bud Fisher, 1924')).toBeInTheDocument()
    expect(container.querySelector('img.feed-image')).toHaveAttribute('src', '/api/v1/memes/Meme0001/image?v=abc&w=960')
  })

  it('links each meme to its page and sizes its image, the first one eagerly', async () => {
    const item = (id: string) => ({
      id,
      image: `/api/v1/memes/${id}/image?v=abc`,
      width: 1500,
      height: 1000,
      likes: 0,
      liked: false,
      source: { id: 'Pnl_0001', title: 'Mutt and Jeff', artist: 'Bud Fisher', circa_year: 1924, source_url: '' },
    })
    route({ '/api/v1/memes': { items: [item('Meme0001'), item('Meme0002')], next_cursor: null } })
    const { container } = renderFunnies()
    const links = await screen.findAllByRole('link', { name: 'Open meme from Mutt and Jeff' })
    expect(links.map((l) => l.getAttribute('href'))).toEqual(['/m/Meme0001', '/m/Meme0002'])
    const [first, second] = Array.from(container.querySelectorAll('img.feed-image'))
    // JPEGs only: the PNG is for Download.
    expect(first?.getAttribute('srcset')).toBe(
      [480, 960, 1200].map((w) => `/api/v1/memes/Meme0001/image?v=abc&w=${String(w)} ${String(w)}w`).join(', '),
    )
    expect(first?.getAttribute('sizes')).toBe('(min-width: 752px) 720px, calc(100vw - 32px)')
    expect(first).toHaveAttribute('loading', 'eager')
    expect(first).toHaveAttribute('fetchpriority', 'high')
    expect(second).toHaveAttribute('loading', 'lazy')
  })

  it('opens on Mix with a session seed and switches to New', async () => {
    const fetchMock = vi.fn<(r: Request) => Promise<Response>>(() => Promise.resolve(Response.json({ items: [], next_cursor: null })))
    vi.stubGlobal('fetch', fetchMock)
    renderFunnies()
    const group = await screen.findByRole('radiogroup', { name: 'Order' })
    expect(within(group).getByRole('radio', { name: 'Mix' })).toBeChecked()
    const memeCalls = () =>
      fetchMock.mock.calls.map(([r]) => new URL(r.url)).filter((u) => u.pathname === '/api/v1/memes')
    await waitFor(() => {
      expect(memeCalls().length).toBeGreaterThan(0)
    })
    const first = memeCalls()[0]
    expect(first?.searchParams.get('order')).toBe('mix')
    expect(Number(first?.searchParams.get('seed'))).toBeGreaterThan(0)

    await userEvent.click(within(group).getByRole('radio', { name: 'New' }))
    await waitFor(() => {
      expect(memeCalls().at(-1)?.searchParams.get('order')).toBe('new')
    })
    expect(memeCalls().at(-1)?.searchParams.has('seed')).toBe(false)
  })

  it('shuffles to a new seed, and hides the shuffle button for good', async () => {
    localStorage.clear()
    const fetchMock = vi.fn<(r: Request) => Promise<Response>>(() =>
      Promise.resolve(Response.json({ items: [], next_cursor: null })),
    )
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('scrollTo', vi.fn())
    const seeds = () =>
      fetchMock.mock.calls
        .map(([r]) => new URL(r.url))
        .filter((u) => u.pathname === '/api/v1/memes')
        .map((u) => u.searchParams.get('seed'))
    const { unmount } = renderFunnies()
    await waitFor(() => {
      expect(seeds().length).toBeGreaterThan(0)
    })
    const before = seeds().at(-1)
    await userEvent.click(screen.getByRole('button', { name: 'Shuffle' }))
    await waitFor(() => {
      expect(seeds().at(-1)).not.toBe(before)
    })

    // Hidden on wide screens by CSS; a phone still shows it beside the order controls.
    await userEvent.click(screen.getByRole('button', { name: 'Hide the shuffle button' }))
    expect(document.querySelector('.shuffle')).toHaveAttribute('data-hidden')
    unmount()
    renderFunnies()
    await screen.findByRole('radiogroup', { name: 'Order' })
    expect(document.querySelector('.shuffle')).toHaveAttribute('data-hidden')
  })

  it('keeps one Shuffle button in the page head, so a phone shows it beside the order controls', async () => {
    localStorage.clear()
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(Response.json({ items: [], next_cursor: null }))))
    const { container } = renderFunnies()
    await screen.findByRole('radiogroup', { name: 'Order' })
    const buttons = screen.getAllByRole('button', { name: 'Shuffle' })
    expect(buttons).toHaveLength(1)
    expect(container.querySelector('.funnies-actions')).toContainElement(buttons[0] ?? null)
  })

  it('keeps keyboard focus on the order control when switching', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(Response.json({ items: [], next_cursor: null }))))
    renderFunnies()
    const group = await screen.findByRole('radiogroup', { name: 'Order' })
    const newRadio = within(group).getByRole('radio', { name: 'New' })
    await userEvent.click(newRadio)
    expect(newRadio).toBeChecked()
    expect(newRadio).toHaveFocus()
  })

  it('shows no shuffle button on New', async () => {
    localStorage.clear()
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(Response.json({ items: [], next_cursor: null }))))
    renderFunnies()
    const group = await screen.findByRole('radiogroup', { name: 'Order' })
    expect(screen.getByRole('button', { name: 'Shuffle' })).toBeInTheDocument()
    await userEvent.click(within(group).getByRole('radio', { name: 'New' }))
    expect(screen.queryByRole('button', { name: 'Shuffle' })).not.toBeInTheDocument()
  })

  it('falls back to panels waiting for a caption when there are no memes', async () => {
    route({
      '/api/v1/memes': { items: [], next_cursor: null },
      '/api/v1/sources': {
        items: [
          {
            id: 'Pnl_0002',
            title: 'Krazy Kat',
            artist: 'George Herriman',
            circa_year: 1919,
            rights: 'public_domain',
            license: null,
            source_url: '',
            width: 400,
            height: 300,
            image: '/api/v1/sources/Pnl_0002/image?v=x',
            thumb: '/api/v1/sources/Pnl_0002/thumb?v=x',
            areas: [],
          },
        ],
        next_cursor: null,
      },
    })
    renderFunnies()
    expect(await screen.findByRole('link', { name: 'Caption this' })).toHaveAttribute('href', '/make/Pnl_0002')
  })

  describe('likes and Top', () => {
    const card = (id: string, over: Record<string, unknown> = {}) => ({
      id,
      image: `/api/v1/memes/${id}/image?v=abc`,
      width: 400,
      height: 300,
      likes: 3,
      liked: false,
      mine: false,
      source: { id: 'Pnl_0001', title: 'Mutt and Jeff', artist: 'Bud Fisher', circa_year: 1924, source_url: '' },
      ...over,
    })

    it('shows a heart with the count on each card, pressed when the caller likes it', async () => {
      auth = setAuth({ isAuthenticated: true })
      route({ '/api/v1/memes': { items: [card('Meme0001', { likes: 1, liked: true }), card('Meme0002', { likes: 12 })], next_cursor: null } })
      renderFunnies()
      const first = await screen.findByRole('button', { name: 'Like, 1 like' })
      expect(first).toHaveAttribute('aria-pressed', 'true')
      const second = screen.getByRole('button', { name: 'Like, 12 likes' })
      expect(second).toHaveAttribute('aria-pressed', 'false')
    })

    it("shows the count only, with no button, on the caller's own meme", async () => {
      auth = setAuth({ isAuthenticated: true })
      route({ '/api/v1/memes': { items: [card('Meme0001', { likes: 6, mine: true }), card('Meme0002', { likes: 2 })], next_cursor: null } })
      renderFunnies()
      expect(await screen.findByRole('img', { name: '6 likes' })).toBeInTheDocument()
      // Only the other card has a heart to press.
      expect(screen.getAllByRole('button', { name: /^Like, / })).toHaveLength(1)
      expect(screen.getByRole('button', { name: 'Like, 2 likes' })).toBeInTheDocument()
    })

    it('does not treat a meme as the caller\'s own when mine is false, signed in or not', async () => {
      route({ '/api/v1/memes': { items: [card('Meme0001', { mine: false })], next_cursor: null } })
      renderFunnies()
      expect(await screen.findByRole('button', { name: 'Like, 3 likes' })).toBeInTheDocument()
    })

    it('offers Top beside Mix and New, and asks for order=top without a seed', async () => {
      const fetchMock = vi.fn<(r: Request) => Promise<Response>>(() => Promise.resolve(Response.json({ items: [], next_cursor: null })))
      vi.stubGlobal('fetch', fetchMock)
      renderFunnies()
      const group = await screen.findByRole('radiogroup', { name: 'Order' })
      expect(within(group).getAllByRole('radio').map((r) => r.closest('label')?.textContent)).toEqual(['Mix', 'New', 'Top'])
      await userEvent.click(within(group).getByRole('radio', { name: 'Top' }))
      await waitFor(() => {
        expect(fetchMock.mock.calls.some(([r]) => new URL(r.url).searchParams.get('order') === 'top')).toBe(true)
      })
      const top = fetchMock.mock.calls.map(([r]) => new URL(r.url)).find((u) => u.searchParams.get('order') === 'top')
      expect(top?.searchParams.has('seed')).toBe(false)
      // Top has nothing to shuffle.
      expect(screen.queryByRole('button', { name: 'Shuffle' })).not.toBeInTheDocument()
    })

    it('waits for sign-in before asking, since each card says whether the caller likes it', () => {
      auth = setAuth({ isLoading: true })
      const fetchMock = vi.fn<(r: Request) => Promise<Response>>(() => Promise.resolve(Response.json({ items: [], next_cursor: null })))
      vi.stubGlobal('fetch', fetchMock)
      renderFunnies()
      expect(screen.getByRole('status')).toHaveTextContent('Loading')
      expect(fetchMock.mock.calls.filter(([r]) => new URL(r.url).pathname === '/api/v1/memes')).toHaveLength(0)
    })

    it('signed out, pressing the heart starts sign-in and sends no like', async () => {
      route({ '/api/v1/memes': { items: [card('Meme0001')], next_cursor: null } })
      const calls = vi.mocked(fetch)
      renderFunnies()
      await userEvent.click(await screen.findByRole('button', { name: 'Like, 3 likes' }))
      expect(auth.loginWithRedirect).toHaveBeenCalledTimes(1)
      expect(calls.mock.calls.some(([r]) => (r as Request).method === 'PUT')).toBe(false)
    })
  })
})
