import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { NotificationItem } from '../api/moderation'
import { MeContext } from '../auth/me-context'
import { me as makeMe, problem, stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { setAuth } from '../test/auth0'
import { Notifications } from './Notifications'
import { notificationText } from './notifications/words'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

const note = (id: string, over: Partial<NotificationItem> = {}): NotificationItem => ({
  id,
  kind: 'meme_hidden',
  meme_id: 'memeAAAA',
  reason: 'Not suitable.',
  created_at: '2026-12-10T10:00:00Z',
  read: false,
  ...over,
})

let calls: Recorded[]
let refresh: ReturnType<typeof vi.fn<() => void>>

function open(pages: NotificationItem[][], extra: (r: Recorded) => Response | undefined = () => undefined) {
  calls = []
  refresh = vi.fn<() => void>()
  let page = 0
  stubApi((r) => {
    calls.push(r)
    if (r.method === 'GET' && r.path === '/api/v1/me/notifications') {
      const items = pages[page] ?? []
      page += 1
      return Response.json({ items, next_cursor: page < pages.length ? `c${String(page)}` : null })
    }
    return extra(r) ?? (r.method === 'POST' ? new Response(null, { status: 204 }) : undefined)
  })
  return render(
    <MeContext value={{ me: makeMe({ unread_notifications: 2 }), loading: false, error: null, refresh, update: () => undefined }}>
      <MemoryRouter>
        <Notifications />
      </MemoryRouter>
    </MeContext>,
  )
}

describe('notificationText', () => {
  it.each([
    ['submission_approved', 'Your meme is now in Funnies.'],
    ['submission_rejected', 'Your meme was not accepted for Funnies.'],
    ['meme_hidden', 'Your meme was hidden.'],
    ['meme_removed', 'Your meme was removed.'],
    ['meme_restored', 'Your meme is back.'],
    ['meme_unfeatured', 'Your meme was taken out of Funnies.'],
    ['appeal_upheld', 'Your appeal was decided: the decision stands.'],
    ['appeal_reversed', 'Your appeal was accepted: the meme is back.'],
    ['account_suspended', 'Your account was suspended.'],
    ['account_unsuspended', 'Your account is active again.'],
  ] as const)('says %s in words', (kind, words) => {
    expect(notificationText({ kind })).toBe(words)
  })
})

describe('Notifications page', () => {
  beforeEach(() => {
    setAuth({ isAuthenticated: true })
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists each notification with what happened, the reason, and a link to its meme', async () => {
    open([[note('n1'), note('n2', { kind: 'account_suspended', meme_id: null, reason: 'Spam.', read: true })]])
    const link = await screen.findByRole('link', { name: /Your meme was hidden\./ })
    expect(link).toHaveAttribute('href', '/m/memeAAAA')
    expect(link).toHaveTextContent('Not suitable.')
    // One about the account has no meme to open.
    expect(screen.getByText('Your account was suspended.').closest('a')).toBeNull()
    expect(screen.getByText('Spam.')).toBeInTheDocument()
  })

  it('lays out a row the same way with and without a link: the text, the reason and the time as separate parts', async () => {
    open([[note('n1', { read: false }), note('n2', { read: true, meme_id: null, kind: 'account_suspended' })]])
    const rows = await screen.findAllByRole('listitem')
    for (const row of rows) {
      // The parts sit side by side as their own elements, so the page can stack them.
      const parts = Array.from(row.querySelectorAll('.note-text, .note-reason, .note-when'))
      expect(parts.map((p) => p.className)).toEqual(['note-text', 'note-reason', 'note-when'])
      expect(new Set(parts.map((p) => p.parentElement)).size).toBe(1)
    }
    // The linked row keeps them inside its link, which is the one block the row stacks.
    expect(rows[0]?.querySelector('a.note-link')?.children).toHaveLength(3)
    expect(rows[1]?.querySelector('a')).toBeNull()
  })

  it('shows unread and read rows with the same parts', async () => {
    open([[note('n1', { read: false }), note('n2', { read: true })]])
    const rows = await screen.findAllByRole('listitem')
    const shape = (row: Element) => Array.from(row.querySelectorAll('*')).map((e) => e.tagName + '.' + e.className)
    expect(shape(rows[0] ?? document.body)).toEqual(shape(rows[1] ?? document.body))
  })

  it('marks unread items, and those only, until it has marked them read', async () => {
    open([[note('n1'), note('n2', { read: true, kind: 'meme_restored' })]])
    const rows = await screen.findAllByRole('listitem')
    expect(rows[0]).toHaveAttribute('data-unread')
    expect(rows[1]).not.toHaveAttribute('data-unread')
  })

  it('marks the unread items it shows read, by their IDs, once, and refreshes the menu count', async () => {
    open([[note('n1'), note('n2', { read: true }), note('n3')]])
    await waitFor(() => {
      expect(refresh).toHaveBeenCalledTimes(1)
    })
    const marks = calls.filter((c) => c.method === 'POST')
    expect(marks).toHaveLength(1)
    expect(marks[0]).toMatchObject({ path: '/api/v1/me/notifications/read', body: { ids: ['n1', 'n3'] } })
  })

  it('marks the next page too when it loads, and only that page\'s IDs', async () => {
    open([[note('n1'), note('n2')], [note('n3'), note('n4', { read: true }), note('n5')]])
    await waitFor(() => {
      expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1)
    })
    await userEvent.click(await screen.findByRole('button', { name: 'More' }))
    await waitFor(() => {
      expect(calls.filter((c) => c.method === 'POST')).toHaveLength(2)
    })
    const bodies = calls.filter((c) => c.method === 'POST').map((c) => c.body)
    expect(bodies).toEqual([{ ids: ['n1', 'n2'] }, { ids: ['n3', 'n5'] }])
    await waitFor(() => {
      expect(refresh).toHaveBeenCalledTimes(2)
    })
  })

  it('leaves what it has not shown unread: nothing beyond the loaded pages is sent', async () => {
    open([[note('n1')], [note('n2')]])
    await waitFor(() => {
      expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1)
    })
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ ids: ['n1'] })
  })

  it('marks nothing read when there is nothing unread', async () => {
    open([[note('n1', { read: true })]])
    await screen.findByRole('listitem')
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(0)
    expect(refresh).not.toHaveBeenCalled()
  })

  it('does not refresh the menu when marking failed', async () => {
    open([[note('n1')]], (r) => (r.method === 'POST' ? problem(500, 'internal', 'x') : undefined))
    await screen.findByRole('listitem')
    await waitFor(() => {
      expect(calls.some((c) => c.method === 'POST')).toBe(true)
    })
    expect(refresh).not.toHaveBeenCalled()
  })

  it('loads more from the next page', async () => {
    open([[note('n1')], [note('n2', { kind: 'meme_restored' })]])
    await userEvent.click(await screen.findByRole('button', { name: 'More' }))
    expect(await screen.findByText('Your meme is back.')).toBeInTheDocument()
  })

  it('says what the page is for when there is nothing', async () => {
    open([[]])
    expect(await screen.findByText('Nothing yet')).toBeInTheDocument()
  })

  it('says so when the list does not load', async () => {
    stubApi((r) => (r.path === '/api/v1/me/notifications' ? problem(500, 'internal', 'x') : undefined))
    render(
      <MeContext value={{ me: makeMe(), loading: false, error: null, refresh: () => undefined, update: () => undefined }}>
        <MemoryRouter>
          <Notifications />
        </MemoryRouter>
      </MeContext>,
    )
    expect(await screen.findByText('Notifications did not load')).toBeInTheDocument()
  })
})
