import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { creditLine } from '../api/sources'
import { Make } from './Make'

function panel(n: number) {
  return {
    id: `00000000-0000-4000-8000-00000000000${n}`,
    title: `Mutt and Jeff ${n}`,
    artist: 'Bud Fisher',
    circa_year: 1922,
    rights: 'public_domain',
    license: null,
    source_url: '',
    width: 640,
    height: 480,
    image: `/api/v1/sources/${n}/image`,
    thumb: `/api/v1/sources/${n}/thumb`,
    areas: [],
  }
}

function renderMake() {
  return render(
    <MemoryRouter>
      <Make />
    </MemoryRouter>,
  )
}

describe('Make', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists panels and loads the next page', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(Response.json({ items: [panel(1), panel(2)], next_cursor: 'c2' }))
      .mockResolvedValueOnce(Response.json({ items: [panel(3)], next_cursor: null }))
    vi.stubGlobal('fetch', fetchMock)
    renderMake()

    expect(await screen.findByRole('img', { name: 'Mutt and Jeff 1' })).toHaveAttribute('src', '/api/v1/sources/1/thumb')
    expect(screen.getByRole('link', { name: /Mutt and Jeff 2/ })).toHaveAttribute('href', `/make/${panel(2).id}`)

    await userEvent.click(screen.getByRole('button', { name: 'More panels' }))
    expect(await screen.findByRole('img', { name: 'Mutt and Jeff 3' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'More panels' })).not.toBeInTheDocument()
    const second = fetchMock.mock.calls[1]?.[0] as Request
    expect(new URL(second.url).searchParams.get('cursor')).toBe('c2')
  })

  it('loads the next page when the end of the list scrolls into view', async () => {
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        constructor(private cb: IntersectionObserverCallback) {}
        observe() {
          // The end of the list is already in view.
          this.cb([{ isIntersecting: true } as IntersectionObserverEntry], this as unknown as IntersectionObserver)
        }
        disconnect() {
          // Nothing to stop: the stub observes once.
        }
      },
    )
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(Response.json({ items: [panel(1)], next_cursor: 'c2' }))
        .mockResolvedValueOnce(Response.json({ items: [panel(2)], next_cursor: null })),
    )
    renderMake()
    expect(await screen.findByRole('img', { name: 'Mutt and Jeff 2' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'More panels' })).not.toBeInTheDocument()
  })

  it('says when there are no panels', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json({ items: [], next_cursor: null })))
    renderMake()
    expect(await screen.findByRole('heading', { name: 'No panels yet' })).toBeInTheDocument()
  })

  it('says when the server does not answer', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('network')))
    renderMake()
    expect(await screen.findByRole('heading', { name: 'Panels did not load' })).toBeInTheDocument()
  })
})

describe('creditLine', () => {
  it.each([
    [{ artist: 'Bud Fisher', circa_year: 1922 }, 'Bud Fisher, 1922'],
    [{ artist: '', circa_year: 1922 }, '1922'],
    [{ artist: 'Bud Fisher', circa_year: null }, 'Bud Fisher'],
  ])('%o is %s', (s, want) => {
    expect(creditLine(s)).toBe(want)
  })
})
