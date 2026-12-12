import { afterEach, describe, expect, it, vi } from 'vitest'
import { loadConfig, parseConfig } from './config'

const valid = {
  authDomain: 'auth.yoububl.test',
  authClientId: 'yoububl-web',
  authAudience: 'https://yoububl.test/api',
}

describe('parseConfig', () => {
  it('returns the three keys', () => {
    expect(parseConfig({ ...valid, extra: 'ignored' })).toEqual(valid)
  })

  it.each([null, 'text', 42])('rejects %j', (value) => {
    expect(() => parseConfig(value)).toThrow('config.json is not an object')
  })

  it('names every missing or empty key', () => {
    expect(() => parseConfig({ authDomain: '', authClientId: 7 })).toThrow(
      'config.json is missing authDomain, authClientId, authAudience',
    )
  })
})

describe('loadConfig', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('fetches /config.json without caching', async () => {
    const fetchMock = vi.fn().mockResolvedValue(Response.json(valid))
    vi.stubGlobal('fetch', fetchMock)
    await expect(loadConfig()).resolves.toEqual(valid)
    expect(fetchMock).toHaveBeenCalledWith('/config.json', { cache: 'no-store' })
  })

  it('fails on a non-200 answer', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('', { status: 404 })))
    await expect(loadConfig()).rejects.toThrow('config.json answered 404')
  })

  it('fails on an invalid body', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json({})))
    await expect(loadConfig()).rejects.toThrow('config.json is missing')
  })
})
