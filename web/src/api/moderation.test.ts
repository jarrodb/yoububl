import { afterEach, describe, expect, it, vi } from 'vitest'
import { problem, stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { READ_BATCH, markRead } from './moderation'

describe('markRead', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  const ids = (n: number) => Array.from({ length: n }, (_, i) => `id${String(i)}`)

  it('sends one request for up to 100 IDs, and more requests for more', async () => {
    const seen: Recorded[] = []
    stubApi((r) => {
      if (r.path !== '/api/v1/me/notifications/read') return undefined
      seen.push(r)
      return new Response(null, { status: 204 })
    })
    expect(await markRead(ids(READ_BATCH))).toBe(true)
    expect(seen).toHaveLength(1)
    seen.length = 0
    expect(await markRead(ids(250))).toBe(true)
    expect(seen.map((r) => (r.body as { ids: string[] }).ids.length)).toEqual([100, 100, 50])
  })

  it('answers false at the first refusal and sends no more', async () => {
    const seen: Recorded[] = []
    stubApi((r) => {
      if (r.path !== '/api/v1/me/notifications/read') return undefined
      seen.push(r)
      return problem(500, 'internal', 'x')
    })
    expect(await markRead(ids(150))).toBe(false)
    expect(seen).toHaveLength(1)
  })

  it('sends nothing for an empty list', async () => {
    const seen: Recorded[] = []
    stubApi((r) => {
      seen.push(r)
      return undefined
    })
    expect(await markRead([])).toBe(true)
    expect(seen).toHaveLength(0)
  })
})
