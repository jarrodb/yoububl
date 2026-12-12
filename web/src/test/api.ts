import { vi } from 'vitest'
import type { Me } from '../client'

export interface Recorded {
  method: string
  path: string
  authorization: string | null
  body: unknown
}

type Handler = (request: Recorded) => Response | undefined

/**
 * Stubs fetch. Every request is recorded; `handler` answers the ones a test
 * cares about and the rest get an empty feed, as the app shell expects.
 */
export function stubApi(handler: Handler = () => undefined) {
  const requests: Recorded[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request) => {
      const text = input.method === 'GET' || input.method === 'DELETE' ? '' : await input.text()
      const recorded: Recorded = {
        method: input.method,
        path: new URL(input.url).pathname,
        authorization: input.headers.get('Authorization'),
        body: text === '' ? null : (JSON.parse(text) as unknown),
      }
      requests.push(recorded)
      return (
        handler(recorded) ??
        (recorded.path === '/api/v1/version'
          ? Response.json({ version: '0.1.0', commit: 'abcdef0123456', render: '1' })
          : Response.json({ items: [], next_cursor: null }))
      )
    }),
  )
  return requests
}

export function problem(status: number, code: string, detail: string): Response {
  return Response.json(
    { type: `https://yoububl.com/problems/${code}`, title: code, status, code, detail },
    { status, headers: { 'Content-Type': 'application/problem+json' } },
  )
}

export function me(overrides: Partial<Me> = {}): Me {
  return {
    id: 'u1',
    handle: 'ada',
    handle_changeable_at: null,
    role: 'user',
    status: 'active',
    created_at: '2026-12-01T00:00:00Z',
    unread_notifications: 0,
    ...overrides,
  }
}
