import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Funnies } from './Funnies'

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

describe('Funnies', () => {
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
            source: { id: 'Pnl_0001', title: 'Mutt and Jeff', artist: 'Bud Fisher', circa_year: 1924, source_url: '' },
          },
        ],
        next_cursor: null,
      },
    })
    const { container } = renderFunnies()
    expect(await screen.findByRole('link', { name: 'Make your own' })).toHaveAttribute('href', '/make/Pnl_0001')
    expect(screen.getByText('Bud Fisher, 1924')).toBeInTheDocument()
    expect(container.querySelector('img.feed-image')).toHaveAttribute('src', '/api/v1/memes/Meme0001/image?v=abc')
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

    await userEvent.click(screen.getByRole('button', { name: 'Hide the shuffle button' }))
    expect(screen.queryByRole('button', { name: 'Shuffle' })).not.toBeInTheDocument()
    unmount()
    renderFunnies()
    await screen.findByRole('radiogroup', { name: 'Order' })
    expect(screen.queryByRole('button', { name: 'Shuffle' })).not.toBeInTheDocument()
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
})
