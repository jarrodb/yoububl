import { renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { MemeDetail } from '../../api/saved'
import type { SourceView } from '../../api/sources'
import { problem, stubApi } from '../../test/api'
import type { Recorded } from '../../test/api'
import { setAuth } from '../../test/auth0'
import { useSeed } from './remix'

vi.mock('@auth0/auth0-react', () => import('../../test/auth0'))

const source = {
  id: 'abcd1234',
  areas: [{ id: 'a1', kind: 'speech', order: 0, seed: [0.2, 0.2], tolerance: 10 }],
} as unknown as SourceView

const hidden: MemeDetail = {
  id: 'parent01',
  image: '/api/v1/memes/parent01/image?v=abc',
  width: 640,
  height: 480,
  source: { id: 'abcd1234', title: 'Mutt and Jeff', artist: 'Bud Fisher', circa_year: 1922, source_url: '' },
  content: { version: 2, areas: [{ area_id: 'a1', text: 'my hidden line' }], added: [] },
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
  status: 'hidden',
  hidden_reason: 'reports',
  created_at: '2026-12-10T10:00:00Z',
}

let calls: Recorded[]
// Only the author may read a hidden meme: anonymous callers get a 404.
let signedIn = false

describe('useSeed', () => {
  beforeEach(() => {
    sessionStorage.clear()
    calls = []
    signedIn = false
    stubApi((r) => {
      if (r.path !== '/api/v1/memes/parent01') return undefined
      calls.push(r)
      return signedIn ? Response.json(hidden) : problem(404, 'not_found', 'x')
    })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('does not ask while sign-in is still being checked', async () => {
    setAuth({ isLoading: true })
    const { result } = renderHook(() => useSeed(source, 'parent01', null))
    // Give an early request the time it would need.
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(calls).toHaveLength(0)
    expect(result.current.status).toBe('loading')
  })

  it('asks again when sign-in settles as the author, and then seeds from the hidden meme', async () => {
    setAuth({ isLoading: true })
    const { result, rerender } = renderHook(() => useSeed(source, 'parent01', null))
    expect(calls).toHaveLength(0)

    signedIn = true
    setAuth({ isLoading: false, isAuthenticated: true })
    rerender()
    await waitFor(() => {
      expect(result.current.status).toBe('ready')
    })
    expect(calls).toHaveLength(1)
    expect(result.current).toMatchObject({ seed: { texts: ['my hidden line'], parentId: 'parent01' }, notice: null })
  })

  it('asks again when the session flips after an anonymous answer', async () => {
    setAuth()
    const { result, rerender } = renderHook(() => useSeed(source, 'parent01', null))
    await waitFor(() => {
      expect(result.current).toMatchObject({ status: 'ready', seed: null })
    })
    expect(calls).toHaveLength(1)

    signedIn = true
    setAuth({ isAuthenticated: true })
    rerender()
    await waitFor(() => {
      expect(result.current).toMatchObject({ status: 'ready', seed: { parentId: 'parent01' } })
    })
    expect(calls).toHaveLength(2)
  })

  it('locks the board of a board meme and leaves a link meme to ?board=', async () => {
    signedIn = true
    setAuth({ isAuthenticated: true })
    stubApi((r) => {
      if (r.path !== '/api/v1/memes/parent01') return undefined
      return Response.json({ ...hidden, mine: false, status: 'published', board: { id: 'brd00001', name: 'Friday strips' } })
    })
    const inBoard = renderHook(() => useSeed(source, 'parent01', null))
    await waitFor(() => {
      expect(inBoard.result.current.status).toBe('ready')
    })
    expect(inBoard.result.current).toMatchObject({ seed: { board: 'brd00001', boardLocked: true } })

    stubApi((r) => (r.path === '/api/v1/memes/parent01' ? Response.json({ ...hidden, status: 'published' }) : undefined))
    const link = renderHook(() => useSeed(source, 'parent01', null))
    await waitFor(() => {
      expect(link.result.current.status).toBe('ready')
    })
    // No opinion: the builder applies ?board= itself.
    expect(link.result.current).toMatchObject({ seed: { boardLocked: false } })
    expect(link.result.current).not.toMatchObject({ seed: { board: expect.anything() as unknown } })
  })
})
