import { render, screen } from '@testing-library/react'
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
