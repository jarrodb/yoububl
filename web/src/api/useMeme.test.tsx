import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { meme } from '../test/fixtures'
import { useMeme } from './useMeme'

interface Held {
  path: string
  resolve: (r: Response) => void
}

/** A fetch whose answers the test gives by hand, so a slow one can land after the page moved on. */
function hold() {
  const held: Held[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(
      (input: Request) =>
        new Promise<Response>((resolve) => {
          held.push({ path: new URL(input.url).pathname, resolve })
        }),
    ),
  )
  const answer = async (path: string, body: unknown, nth = 0, status = 200) => {
    await waitFor(() => {
      expect(held.filter((h) => h.path === path).length).toBeGreaterThan(nth)
    })
    await act(async () => {
      held.filter((h) => h.path === path)[nth]?.resolve(Response.json(body, { status }))
      await Promise.resolve()
    })
  }
  return { held, answer }
}

describe('useMeme refetch', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('swaps in the new meme and answers with its image path', async () => {
    const h = hold()
    const { result } = renderHook(() => useMeme('memeAAAA', true, true))
    await h.answer('/api/v1/memes/memeAAAA', meme({ id: 'memeAAAA', image: '/a?exp=1' }))
    await waitFor(() => {
      expect(result.current.meme.status).toBe('ready')
    })
    let image: string | null = null
    const pending = result.current.refetch().then((v) => {
      image = v
    })
    await h.answer('/api/v1/memes/memeAAAA', meme({ id: 'memeAAAA', image: '/a?exp=2' }), 1)
    await act(async () => {
      await pending
    })
    expect(image).toBe('/a?exp=2')
    expect(result.current.meme).toMatchObject({ status: 'ready', meme: { image: '/a?exp=2' } })
  })

  it('ignores a refresh for one meme that lands after the page moved to another', async () => {
    const h = hold()
    const { result, rerender } = renderHook(({ id }) => useMeme(id, true, true), { initialProps: { id: 'memeAAAA' } })
    await h.answer('/api/v1/memes/memeAAAA', meme({ id: 'memeAAAA' }))
    await waitFor(() => {
      expect(result.current.meme.status).toBe('ready')
    })
    // A's refresh goes out, then the page moves on to B before it answers.
    let image: string | null = 'unset'
    const refreshing = result.current.refetch().then((v) => {
      image = v
    })
    await waitFor(() => {
      expect(h.held.filter((x) => x.path === '/api/v1/memes/memeAAAA')).toHaveLength(2)
    })
    rerender({ id: 'memeBBBB' })
    expect(result.current.meme.status).toBe('loading')
    await h.answer('/api/v1/memes/memeAAAA', meme({ id: 'memeAAAA', image: '/a?exp=late' }), 1)
    await act(async () => {
      await refreshing
    })
    // A's late answer neither lands nor ends B's loading.
    expect(image).toBeNull()
    expect(result.current.meme.status).toBe('loading')
    // B's own answer does.
    await h.answer('/api/v1/memes/memeBBBB', meme({ id: 'memeBBBB', image: '/b?exp=1' }))
    await waitFor(() => {
      expect(result.current.meme).toMatchObject({ status: 'ready', meme: { id: 'memeBBBB' } })
    })
  })

  it('ignores a refresh that lands after the session changed', async () => {
    const h = hold()
    const { result, rerender } = renderHook(({ signedIn }) => useMeme('memeAAAA', true, signedIn), { initialProps: { signedIn: false } })
    await h.answer('/api/v1/memes/memeAAAA', meme({ id: 'memeAAAA' }))
    await waitFor(() => {
      expect(result.current.meme.status).toBe('ready')
    })
    let image: string | null = 'unset'
    const refreshing = result.current.refetch().then((v) => {
      image = v
    })
    await waitFor(() => {
      expect(h.held.filter((x) => x.path === '/api/v1/memes/memeAAAA')).toHaveLength(2)
    })
    rerender({ signedIn: true })
    expect(result.current.meme.status).toBe('loading')
    await h.answer('/api/v1/memes/memeAAAA', meme({ id: 'memeAAAA', image: '/anon-copy' }), 1)
    await act(async () => {
      await refreshing
    })
    expect(image).toBeNull()
    expect(result.current.meme.status).toBe('loading')
  })

  it('shows missing when the refresh says the meme is gone for this viewer', async () => {
    const h = hold()
    const { result } = renderHook(() => useMeme('memeAAAA', true, true))
    await h.answer('/api/v1/memes/memeAAAA', meme({ id: 'memeAAAA' }))
    await waitFor(() => {
      expect(result.current.meme.status).toBe('ready')
    })
    let image: string | null = 'unset'
    const refreshing = result.current.refetch().then((v) => {
      image = v
    })
    await h.answer('/api/v1/memes/memeAAAA', { status: 404, code: 'not_found', title: 'Not Found' }, 1, 404)
    await act(async () => {
      await refreshing
    })
    expect(image).toBeNull()
    expect(result.current.meme.status).toBe('missing')
  })

  it('keeps the meme on screen when the refresh fails for another reason', async () => {
    const h = hold()
    const { result } = renderHook(() => useMeme('memeAAAA', true, true))
    await h.answer('/api/v1/memes/memeAAAA', meme({ id: 'memeAAAA' }))
    await waitFor(() => {
      expect(result.current.meme.status).toBe('ready')
    })
    const refreshing = result.current.refetch()
    await h.answer('/api/v1/memes/memeAAAA', { status: 503, title: 'Unavailable' }, 1, 503)
    await act(async () => {
      await refreshing
    })
    expect(result.current.meme).toMatchObject({ status: 'ready', meme: { id: 'memeAAAA' } })
  })
})
