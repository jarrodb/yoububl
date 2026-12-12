import { renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { client } from '../client/client.gen'
import { stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { useMemes } from './memes'

describe('useMemes', () => {
  afterEach(() => {
    client.setConfig({ auth: undefined })
    vi.unstubAllGlobals()
  })

  function run(order: 'mix' | 'new' | 'top') {
    const seen: Recorded[] = []
    stubApi((r) => {
      if (r.path === '/api/v1/memes') seen.push(r)
      return undefined
    })
    const { result } = renderHook(() => useMemes(order, 7))
    return { seen, result }
  }

  it('sends the signed-in caller\'s token, since each meme says whether they like it', async () => {
    client.setConfig({ auth: () => 'tok' })
    const { seen, result } = run('top')
    await waitFor(() => {
      expect(result.current.state.status).toBe('ready')
    })
    expect(seen[0]?.authorization).toBe('Bearer tok')
  })

  it('goes without a token when signed out', async () => {
    const { seen, result } = run('new')
    await waitFor(() => {
      expect(result.current.state.status).toBe('ready')
    })
    expect(seen[0]?.authorization).toBeNull()
  })
})
