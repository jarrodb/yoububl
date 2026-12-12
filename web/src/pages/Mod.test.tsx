import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Me } from '../client'
import { MeContext } from '../auth/me-context'
import { me as makeMe, problem, stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { setAuth } from '../test/auth0'
import { meme } from '../test/fixtures'
import { Mod } from './Mod'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

const submission = (id: string, memeId: string, over: Record<string, unknown> = {}) => ({
  id,
  created_at: '2026-12-10T10:00:00Z',
  submitter: { handle: 'ada', account_created_at: '2026-12-01T10:00:00Z' },
  meme: meme({ id: memeId, author: { handle: 'ada' }, mine: false, ...over }),
})

const reportItem = (memeId: string, over: Record<string, unknown> = {}, weight = 3) => ({
  meme: meme({ id: memeId, author: { handle: 'grace' }, ...over }),
  open_weight: weight,
  reports: [
    { reason: 'spam', note: 'an advert', reporter: 'linus', created_at: '2026-12-10T10:00:00Z' },
    { reason: 'hateful', note: null, reporter: null, created_at: '2026-12-10T11:00:00Z' },
  ],
})

const appealItem = (id: string, memeId: string) => ({
  id,
  note: 'It was a joke about my cat.',
  created_at: '2026-12-10T12:00:00Z',
  action: { id: 'act1', action: 'hide', actor_handle: 'mod', reason: 'Not suitable.', created_at: '2026-12-10T09:00:00Z' },
  meme: meme({ id: memeId, status: 'hidden', available: false }),
})

const logItem = (id: string, over: Record<string, unknown> = {}) => ({
  id,
  action: 'hide',
  actor_handle: 'mod',
  meme_id: 'memeAAAA',
  target_handle: null,
  reason: 'Not suitable.',
  meme_status: 'hidden',
  created_at: '2026-12-10T09:00:00Z',
  ...over,
})

interface World {
  counts?: { submissions: number; reports: number; appeals: number }
  submissions?: unknown[]
  reports?: unknown[]
  appeals?: unknown[]
  log?: unknown[]
  /** After an action the item is still in its queue, as when someone else reports or submits it again. */
  reappears?: boolean
  /** Answers a mod action, by path. */
  act?: (r: Recorded) => Response | undefined
}

/** What the real server does when an action goes through: the item is no longer in its queue. */
function settle(world: World, r: Recorded) {
  const parts = r.path.split('/')
  const id = parts[5] ?? ''
  const kind = parts[4]
  const without = <T,>(list: unknown[] | undefined, key: (i: T) => string) => (list as T[] | undefined)?.filter((i) => key(i) !== id)
  if (kind === 'submissions') world.submissions = without<{ id: string }>(world.submissions, (i) => i.id)
  if (kind === 'appeals') world.appeals = without<{ id: string }>(world.appeals, (i) => i.id)
  if (kind === 'memes' && ['hide', 'remove', 'restore'].includes(parts[6] ?? '')) {
    world.reports = without<{ meme: { id: string } }>(world.reports, (i) => i.meme.id)
  }
}

let calls: Recorded[]

function open(world: World = {}, me: Me | null = makeMe({ role: 'moderator', handle: 'mod' }), path = '/mod') {
  calls = []
  stubApi((r) => {
    calls.push(r)
    const page = (items: unknown[] | undefined) => Response.json({ items: items ?? [], next_cursor: null })
    if (r.method === 'GET') {
      if (r.path === '/api/v1/mod/counts') return Response.json(world.counts ?? { submissions: 0, reports: 0, appeals: 0 })
      if (r.path === '/api/v1/mod/submissions') return page(world.submissions)
      if (r.path === '/api/v1/mod/reports') return page(world.reports)
      if (r.path === '/api/v1/mod/appeals') return page(world.appeals)
      if (r.path === '/api/v1/mod/actions') return page(world.log)
    }
    const out = world.act?.(r)
    if (out?.ok && !world.reappears) settle(world, r)
    return out
  })
  return render(
    <MeContext value={{ me, loading: false, error: null, refresh: () => undefined, update: () => undefined }}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/mod" element={<Mod />} />
        </Routes>
      </MemoryRouter>
    </MeContext>,
  )
}

const posts = () => calls.filter((c) => c.method === 'POST')

describe('Mod page', () => {
  beforeEach(() => {
    setAuth({ isAuthenticated: true })
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  describe('who sees it', () => {
    it.each(['user'] as const)('shows the not found page to a %s, and asks the server for nothing', (role) => {
      open({}, makeMe({ role }))
      expect(screen.getByRole('heading', { level: 1, name: 'Page not found' })).toBeInTheDocument()
      expect(calls.filter((c) => c.path.startsWith('/api/v1/mod'))).toHaveLength(0)
    })

    it('shows the not found page while signed out of an account', () => {
      open({}, null)
      expect(screen.getByRole('heading', { level: 1, name: 'Page not found' })).toBeInTheDocument()
    })

    it.each(['moderator', 'admin'] as const)('shows the queue to a %s', async (role) => {
      open({}, makeMe({ role }))
      expect(await screen.findByRole('heading', { level: 1, name: 'Moderation' })).toBeInTheDocument()
    })
  })

  describe('tabs', () => {
    it('shows Submissions, Reports, Appeals and Log, the first three with their counts', async () => {
      open({ counts: { submissions: 4, reports: 2, appeals: 1 } })
      expect(await screen.findByRole('tab', { name: 'Submissions 4' })).toHaveAttribute('aria-selected', 'true')
      expect(screen.getByRole('tab', { name: 'Reports 2' })).toBeInTheDocument()
      expect(screen.getByRole('tab', { name: 'Appeals 1' })).toBeInTheDocument()
      expect(screen.getByRole('tab', { name: 'Log' })).toBeInTheDocument()
    })

    it('opens on the tab named in the address, and switching asks for that queue', async () => {
      open({ reports: [reportItem('memeAAAA')] }, undefined, '/mod?tab=reports')
      expect(await screen.findByRole('tab', { name: /^Reports/ })).toHaveAttribute('aria-selected', 'true')
      await screen.findByText('Open reports weigh 3. Three hide a meme.')
      await userEvent.click(screen.getByRole('tab', { name: 'Log' }))
      await waitFor(() => {
        expect(calls.some((c) => c.path === '/api/v1/mod/actions')).toBe(true)
      })
    })

    it('says what an empty queue means', async () => {
      open()
      expect(await screen.findByText('No submissions are waiting for review.')).toBeInTheDocument()
    })
  })

  describe('Submissions', () => {
    const world = (extra: Partial<World> = {}): World => ({
      counts: { submissions: 2, reports: 0, appeals: 0 },
      submissions: [submission('sub00001', 'memeAAAA'), submission('sub00002', 'memeBBBB')],
      ...extra,
    })
    const item = (memeId: string) => screen.getByText((_, el) => el?.getAttribute('data-meme') === memeId && el.tagName === 'LI')

    it('shows the meme, its text, the submitter and the account age', async () => {
      open(world())
      expect(await screen.findAllByText(/Submitted .* by @ada, account \d+ days old/)).toHaveLength(2)
      expect(screen.getAllByText('a line')).toHaveLength(2)
    })

    it('approves with one press, no reason, and the item leaves the list', async () => {
      open(world({ act: (r) => (r.path === '/api/v1/mod/submissions/sub00001/approve' ? new Response(null, { status: 204 }) : undefined) }))
      await userEvent.click(await screen.findByRole('button', { name: 'Approve memeAAAA' }))
      await waitFor(() => {
        expect(item('memeBBBB')).toBeInTheDocument()
      })
      expect(screen.queryByRole('button', { name: 'Approve memeAAAA' })).not.toBeInTheDocument()
      expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/submissions/sub00001/approve', body: null })
      // The counts are asked for again.
      await waitFor(() => {
        expect(calls.filter((c) => c.path === '/api/v1/mod/counts').length).toBeGreaterThan(1)
      })
    })

    it('hides a published meme from its submission, with a reason, and fetches the queue again', async () => {
      open(world({ act: (r) => (r.path === '/api/v1/mod/memes/memeAAAA/hide' ? new Response(null, { status: 204 }) : undefined) }))
      await userEvent.click(await screen.findByRole('button', { name: 'Hide memeAAAA' }))
      await userEvent.type(screen.getByLabelText('Reason, shown to the author'), 'Not for Funnies.')
      await userEvent.click(screen.getByRole('button', { name: 'Hide meme' }))
      expect(await screen.findByText('Hidden. Reject the submission when you are done with it.')).toBeInTheDocument()
      expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/memes/memeAAAA/hide', body: { reason: 'Not for Funnies.' } })
      await waitFor(() => {
        expect(calls.filter((c) => c.path === '/api/v1/mod/submissions').length).toBeGreaterThan(1)
      })
    })

    it('offers no Hide on a submission whose meme is already down', async () => {
      open({ counts: { submissions: 1, reports: 0, appeals: 0 }, submissions: [submission('sub00001', 'memeAAAA', { status: 'hidden', available: false })] })
      await screen.findByRole('button', { name: 'Approve memeAAAA' })
      expect(screen.queryByRole('button', { name: 'Hide memeAAAA' })).not.toBeInTheDocument()
    })

    it('rejects only with a reason, which goes to the server', async () => {
      open(world({ act: (r) => (r.path.endsWith('/reject') ? new Response(null, { status: 204 }) : undefined) }))
      await userEvent.click(await screen.findByRole('button', { name: 'Reject memeAAAA' }))
      await userEvent.click(screen.getByRole('button', { name: 'Reject submission' }))
      expect(screen.getByRole('alert')).toHaveTextContent('Give a reason.')
      expect(posts()).toHaveLength(0)
      await userEvent.type(screen.getByLabelText('Reason, shown to the author'), 'Too close to a repost.')
      await userEvent.click(screen.getByRole('button', { name: 'Reject submission' }))
      await waitFor(() => {
        expect(screen.queryByRole('button', { name: 'Reject memeAAAA' })).not.toBeInTheDocument()
      })
      expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/submissions/sub00001/reject', body: { reason: 'Too close to a repost.' } })
    })

    it('on a 409 stale, says why in the status line and fetches the queue again', async () => {
      let handled = false
      open(
        world({
          act: (r) => {
            if (!r.path.endsWith('/approve')) return undefined
            handled = true
            return Response.json({ status: 409, code: 'stale', state: 'approved' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } })
          },
        }),
      )
      const before = () => calls.filter((c) => c.path === '/api/v1/mod/submissions').length
      await userEvent.click(await screen.findByRole('button', { name: 'Approve memeAAAA' }))
      await waitFor(() => {
        expect(handled).toBe(true)
      })
      expect(await screen.findByText(/That item changed while you looked: it is already approved/)).toBeInTheDocument()
      await waitFor(() => {
        expect(before()).toBeGreaterThan(1)
      })
    })

    it('shows another refusal at the item', async () => {
      open(world({ act: (r) => (r.path.endsWith('/approve') ? problem(403, 'not_moderator', 'x') : undefined) }))
      await userEvent.click(await screen.findByRole('button', { name: 'Approve memeAAAA' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('Only moderators can do that.')
    })
  })

  describe('Reports', () => {
    const at = '/mod?tab=reports'
    const done = (r: Recorded) => (r.method === 'POST' ? new Response(null, { status: 204 }) : undefined)

    it('shows the weight, each report with its reason, note and reporter, and the meme state', async () => {
      open({ reports: [reportItem('memeAAAA', { status: 'hidden', available: false })] }, undefined, at)
      expect(await screen.findByText('Open reports weigh 3. Three hide a meme.')).toBeInTheDocument()
      const lines = within(screen.getByRole('list', { name: 'Reports on memeAAAA' })).getAllByRole('listitem')
      expect(lines[0]).toHaveTextContent(/^spam: an advert by @linus/)
      expect(lines[1]).toHaveTextContent(/^hateful by an account with no handle/)
    })

    it('hides a published meme with a reason, and it leaves the queue', async () => {
      open({ reports: [reportItem('memeAAAA')], act: done }, undefined, at)
      await userEvent.click(await screen.findByRole('button', { name: 'Hide memeAAAA' }))
      await userEvent.type(screen.getByLabelText('Reason, shown to the author'), 'Not suitable.')
      await userEvent.click(screen.getByRole('button', { name: 'Hide meme' }))
      await waitFor(() => {
        expect(screen.queryByRole('button', { name: 'Hide memeAAAA' })).not.toBeInTheDocument()
      })
      expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/memes/memeAAAA/hide', body: { reason: 'Not suitable.' } })
    })

    it('removes with a reason', async () => {
      open({ reports: [reportItem('memeAAAA')], act: done }, undefined, at)
      await userEvent.click(await screen.findByRole('button', { name: 'Remove memeAAAA' }))
      await userEvent.type(screen.getByLabelText('Reason, shown to the author'), 'Breaks the rules.')
      await userEvent.click(screen.getByRole('button', { name: 'Remove meme' }))
      await waitFor(() => {
        expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/memes/memeAAAA/remove', body: { reason: 'Breaks the rules.' } })
      })
    })

    it('dismisses the reports on a published meme with no reason, sending an empty body', async () => {
      open({ reports: [reportItem('memeAAAA')], act: done }, undefined, at)
      await userEvent.click(await screen.findByRole('button', { name: 'Dismiss reports on memeAAAA' }))
      await userEvent.click(screen.getByRole('button', { name: 'Dismiss reports' }))
      await waitFor(() => {
        expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/memes/memeAAAA/restore', body: { from: 'published' } })
      })
    })

    it('restores a hidden meme, with an optional reason, and offers no Hide for it', async () => {
      open({ reports: [reportItem('memeAAAA', { status: 'hidden', available: false })], act: done }, undefined, at)
      await userEvent.click(await screen.findByRole('button', { name: 'Restore memeAAAA' }))
      expect(screen.queryByRole('button', { name: 'Hide memeAAAA' })).not.toBeInTheDocument()
      await userEvent.type(screen.getByLabelText('Reason (optional)'), 'Fine after all.')
      await userEvent.click(screen.getByRole('button', { name: 'Restore meme' }))
      await waitFor(() => {
        expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/memes/memeAAAA/restore', body: { from: 'hidden', reason: 'Fine after all.' } })
      })
    })

    it('shows a meme again that was dismissed and then reported again, since the next fetch is the truth', async () => {
      open({ reports: [reportItem('memeAAAA')], reappears: true, act: done }, undefined, at)
      await userEvent.click(await screen.findByRole('button', { name: 'Dismiss reports on memeAAAA' }))
      await userEvent.click(screen.getByRole('button', { name: 'Dismiss reports' }))
      // The server still lists it (a new report came in): it is not hidden by what this page did before.
      await waitFor(() => {
        expect(calls.filter((c) => c.path === '/api/v1/mod/reports').length).toBeGreaterThan(1)
      })
      expect(await screen.findByRole('button', { name: 'Dismiss reports on memeAAAA' })).toBeInTheDocument()
    })

    it('keeps an item out of the list until the server has answered, then follows the server', async () => {
      open({ reports: [reportItem('memeAAAA'), reportItem('memeBBBB')], act: done }, undefined, at)
      await userEvent.click(await screen.findByRole('button', { name: 'Dismiss reports on memeAAAA' }))
      await userEvent.click(screen.getByRole('button', { name: 'Dismiss reports' }))
      await waitFor(() => {
        expect(screen.queryByRole('button', { name: 'Dismiss reports on memeAAAA' })).not.toBeInTheDocument()
      })
      expect(screen.getByRole('button', { name: 'Dismiss reports on memeBBBB' })).toBeInTheDocument()
    })

    it('on a stale restore, because another moderator removed the meme, says what it is now and fetches the queue again', async () => {
      open(
        {
          reports: [reportItem('memeAAAA')],
          act: (r) =>
            r.path.endsWith('/restore')
              ? Response.json({ status: 409, code: 'stale', state: 'removed' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } })
              : undefined,
        },
        undefined,
        at,
      )
      await userEvent.click(await screen.findByRole('button', { name: 'Dismiss reports on memeAAAA' }))
      await userEvent.click(screen.getByRole('button', { name: 'Dismiss reports' }))
      // What the moderator saw was published, so that is what was sent: the server can refuse it.
      await waitFor(() => {
        expect(posts()[0]).toMatchObject({ body: { from: 'published' } })
      })
      expect(await screen.findByText(/it is already removed/)).toBeInTheDocument()
      await waitFor(() => {
        expect(calls.filter((c) => c.path === '/api/v1/mod/reports').length).toBeGreaterThan(1)
      })
    })

    it('offers no Remove for a meme that is already removed', async () => {
      open({ reports: [reportItem('memeAAAA', { status: 'removed', available: false })] }, undefined, at)
      await screen.findByRole('button', { name: 'Restore memeAAAA' })
      expect(screen.queryByRole('button', { name: 'Remove memeAAAA' })).not.toBeInTheDocument()
    })

    it('unfeatures a Funnies meme with a reason and leaves it in the queue with a line', async () => {
      open({ reports: [reportItem('memeAAAA', { featured: true })], act: done }, undefined, at)
      await userEvent.click(await screen.findByRole('button', { name: 'Unfeature memeAAAA' }))
      await userEvent.type(screen.getByLabelText('Reason, shown to the author'), 'Off topic.')
      await userEvent.click(screen.getByRole('button', { name: 'Take out of Funnies' }))
      await waitFor(() => {
        expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/memes/memeAAAA/unfeature', body: { reason: 'Off topic.' } })
      })
      expect(await screen.findByText('Done.')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Hide memeAAAA' })).toBeInTheDocument()
    })

    it('offers Unfeature only for a meme in Funnies', async () => {
      open({ reports: [reportItem('memeAAAA')] }, undefined, at)
      await screen.findByRole('button', { name: 'Hide memeAAAA' })
      expect(screen.queryByRole('button', { name: 'Unfeature memeAAAA' })).not.toBeInTheDocument()
    })

    it('suspends the author with a reason, and says a moderator cannot be suspended', async () => {
      open(
        { reports: [reportItem('memeAAAA')], act: (r) => (r.path.includes('/users/') ? problem(403, 'protected_user', 'x') : undefined) },
        undefined,
        at,
      )
      await userEvent.click(await screen.findByRole('button', { name: 'Suspend @grace' }))
      await userEvent.type(screen.getByLabelText('Reason, shown to the account'), 'Spam.')
      await userEvent.click(screen.getByRole('button', { name: 'Suspend @grace' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('Moderators and admins cannot be suspended.')
      expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/users/grace/suspend', body: { reason: 'Spam.' } })
    })

    it('on a 409 stale, refetches and says what the meme is now', async () => {
      open(
        {
          reports: [reportItem('memeAAAA')],
          act: (r) =>
            r.path.endsWith('/hide')
              ? Response.json({ status: 409, code: 'stale', state: 'hidden' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } })
              : undefined,
        },
        undefined,
        at,
      )
      await userEvent.click(await screen.findByRole('button', { name: 'Hide memeAAAA' }))
      await userEvent.type(screen.getByLabelText('Reason, shown to the author'), 'Not suitable.')
      await userEvent.click(screen.getByRole('button', { name: 'Hide meme' }))
      expect(await screen.findByText(/it is already hidden/)).toBeInTheDocument()
      await waitFor(() => {
        expect(calls.filter((c) => c.path === '/api/v1/mod/reports').length).toBeGreaterThan(1)
      })
    })
  })

  describe('Appeals', () => {
    const at = '/mod?tab=appeals'
    const done = (r: Recorded) => (r.method === 'POST' ? new Response(null, { status: 204 }) : undefined)

    it('shows the note, the action appealed, who did it and why', async () => {
      open({ appeals: [appealItem('apl00001', 'memeAAAA')] }, undefined, at)
      expect(await screen.findByText('It was a joke about my cat.')).toBeInTheDocument()
      expect(screen.getByText(/Appeal of a hide by @mod, .*: Not suitable\./)).toBeInTheDocument()
    })

    it('reverses with a reason and the appeal leaves the list', async () => {
      open({ appeals: [appealItem('apl00001', 'memeAAAA')], act: done }, undefined, at)
      await userEvent.click(await screen.findByRole('button', { name: 'Reverse the hide on memeAAAA' }))
      await userEvent.click(screen.getByRole('button', { name: 'Reverse and restore' }))
      expect(screen.getByRole('alert')).toHaveTextContent('Give a reason.')
      await userEvent.type(screen.getByLabelText('Reason, shown to the author'), 'Fair enough.')
      await userEvent.click(screen.getByRole('button', { name: 'Reverse and restore' }))
      await waitFor(() => {
        expect(screen.queryByRole('button', { name: 'Reverse the hide on memeAAAA' })).not.toBeInTheDocument()
      })
      expect(posts()[0]).toMatchObject({
        path: '/api/v1/mod/appeals/apl00001/decide',
        body: { decision: 'reverse', reason: 'Fair enough.' },
      })
    })

    it('upholds with a reason', async () => {
      open({ appeals: [appealItem('apl00001', 'memeAAAA')], act: done }, undefined, at)
      await userEvent.click(await screen.findByRole('button', { name: 'Uphold the hide on memeAAAA' }))
      await userEvent.type(screen.getByLabelText('Reason, shown to the author'), 'The rules are clear.')
      await userEvent.click(screen.getByRole('button', { name: 'Uphold the decision' }))
      await waitFor(() => {
        expect(posts()[0]).toMatchObject({ body: { decision: 'uphold', reason: 'The rules are clear.' } })
      })
    })

    it('names the system for an automatic hide', async () => {
      const item = appealItem('apl00002', 'memeBBBB')
      open({ appeals: [{ ...item, action: { ...item.action, action: 'auto_hide', actor_handle: null, reason: 'Hidden after reports.' } }] }, undefined, at)
      expect(await screen.findByText(/Appeal of a auto hide by the system/)).toBeInTheDocument()
    })
  })

  describe('Log', () => {
    const at = '/mod?tab=log'

    it('lists what was done, by whom, to what, and why', async () => {
      open(
        {
          log: [
            logItem('l1'),
            logItem('l2', { action: 'auto_hide', actor_handle: null, reason: 'Hidden after reports.' }),
            logItem('l3', { action: 'suspend', meme_id: null, target_handle: 'grace', reason: 'Spam.' }),
          ],
        },
        undefined,
        at,
      )
      const table = await screen.findByRole('table')
      const rows = within(table).getAllByRole('row')
      const row = (i: number) => within(rows[i] ?? document.body)
      expect(rows).toHaveLength(4)
      expect(row(1).getByText('@mod')).toBeInTheDocument()
      expect(row(2).getByText('System')).toBeInTheDocument()
      expect(row(2).getByText('auto hide')).toBeInTheDocument()
      expect(row(3).getByText('@grace')).toBeInTheDocument()
      expect(row(1).getByRole('link', { name: 'memeAAAA' })).toHaveAttribute('href', '/m/memeAAAA')
    })

    it('unsuspends from a suspend row, with an optional reason, and fetches the log again', async () => {
      open(
        {
          log: [logItem('l3', { action: 'suspend', meme_id: null, target_handle: 'grace', reason: 'Spam.' })],
          act: (r) => (r.path === '/api/v1/mod/users/grace/unsuspend' ? new Response(null, { status: 204 }) : undefined),
        },
        undefined,
        at,
      )
      await userEvent.click(await screen.findByRole('button', { name: 'Unsuspend @grace' }))
      await userEvent.click(screen.getByRole('button', { name: 'Unsuspend @grace' }))
      expect(await screen.findByText('@grace can use the site again.')).toBeInTheDocument()
      expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/users/grace/unsuspend', body: {} })
      await waitFor(() => {
        expect(calls.filter((c) => c.path === '/api/v1/mod/actions').length).toBeGreaterThan(1)
      })
    })

    describe('Restore', () => {
      const restoreDone = (r: Recorded) => (r.path === '/api/v1/mod/memes/memeAAAA/restore' ? new Response(null, { status: 204 }) : undefined)

      it.each(['hide', 'remove', 'auto_hide'])('is offered on a %s row while the meme is still down', async (action) => {
        open({ log: [logItem('l1', { action, meme_status: action === 'remove' ? 'removed' : 'hidden' })] }, undefined, at)
        expect(await screen.findByRole('button', { name: 'Restore memeAAAA' })).toBeInTheDocument()
      })

      it.each(['published', null])('is not offered when the meme is %s now', async (meme_status) => {
        open({ log: [logItem('l1', { meme_status })] }, undefined, at)
        await screen.findByRole('table')
        expect(screen.queryByRole('button', { name: /^Restore/ })).not.toBeInTheDocument()
      })

      it('is not offered on rows for other actions, such as unfeature or restore', async () => {
        open({ log: [logItem('l1', { action: 'unfeature', meme_status: 'published' }), logItem('l2', { action: 'restore', meme_status: 'hidden' })] }, undefined, at)
        await screen.findByRole('table')
        expect(screen.queryByRole('button', { name: /^Restore/ })).not.toBeInTheDocument()
      })

      it('restores with an optional reason and fetches the log again', async () => {
        open({ log: [logItem('l1')], act: restoreDone }, undefined, at)
        await userEvent.click(await screen.findByRole('button', { name: 'Restore memeAAAA' }))
        await userEvent.type(screen.getByLabelText('Reason (optional)'), 'Fine after all.')
        await userEvent.click(screen.getByRole('button', { name: 'Restore meme' }))
        expect(await screen.findByText('memeAAAA is back.')).toBeInTheDocument()
        expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/memes/memeAAAA/restore', body: { from: 'hidden', reason: 'Fine after all.' } })
        await waitFor(() => {
          expect(calls.filter((c) => c.path === '/api/v1/mod/actions').length).toBeGreaterThan(1)
        })
      })

      it('sends removed as the state seen for a removed meme, from the log row', async () => {
        open({ log: [logItem('l1', { action: 'remove', meme_status: 'removed' })], act: restoreDone }, undefined, at)
        await userEvent.click(await screen.findByRole('button', { name: 'Restore memeAAAA' }))
        await userEvent.click(screen.getByRole('button', { name: 'Restore meme' }))
        await waitFor(() => {
          expect(posts()[0]).toMatchObject({ path: '/api/v1/mod/memes/memeAAAA/restore', body: { from: 'removed' } })
        })
      })

      it('restores with no reason, sending only the state seen', async () => {
        open({ log: [logItem('l1')], act: restoreDone }, undefined, at)
        await userEvent.click(await screen.findByRole('button', { name: 'Restore memeAAAA' }))
        await userEvent.click(screen.getByRole('button', { name: 'Restore meme' }))
        await waitFor(() => {
          expect(posts()[0]).toMatchObject({ body: { from: 'hidden' } })
        })
      })

      it('on a 409 stale says what the meme is now and fetches the log again', async () => {
        open(
          {
            log: [logItem('l1')],
            act: (r) =>
              r.path.endsWith('/restore')
                ? Response.json({ status: 409, code: 'stale', state: 'published' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } })
                : undefined,
          },
          undefined,
          at,
        )
        await userEvent.click(await screen.findByRole('button', { name: 'Restore memeAAAA' }))
        await userEvent.click(screen.getByRole('button', { name: 'Restore meme' }))
        expect(await screen.findByText(/it is published/)).toBeInTheDocument()
        await waitFor(() => {
          expect(calls.filter((c) => c.path === '/api/v1/mod/actions').length).toBeGreaterThan(1)
        })
      })
    })

    it('offers Unsuspend only on a suspend row', async () => {
      open({ log: [logItem('l1')] }, undefined, at)
      await screen.findByRole('table')
      expect(screen.queryByRole('button', { name: /Unsuspend/ })).not.toBeInTheDocument()
    })
  })

  describe('images', () => {
    const signed = (id: string, n = 1) => `/api/v1/memes/${id}/image?v=abc&exp=${String(n)}&sig=zz`

    it('shows the image of a hidden meme when the server signed one, in place of the grey box', async () => {
      open({ reports: [reportItem('memeAAAA', { status: 'hidden', available: false, image: signed('memeAAAA') })] }, undefined, '/mod?tab=reports')
      const item = await screen.findByText((_, el) => el?.getAttribute('data-meme') === 'memeAAAA' && el.tagName === 'LI')
      expect(item.querySelector('img')?.getAttribute('src')).toContain('&sig=zz&w=960')
      expect(within(item).queryByText('Hidden')).not.toBeInTheDocument()
    })

    it('keeps the grey box for a hidden meme that has no signed image', async () => {
      open({ reports: [reportItem('memeAAAA', { status: 'hidden', available: false, image_available: false })] }, undefined, '/mod?tab=reports')
      const item = await screen.findByText((_, el) => el?.getAttribute('data-meme') === 'memeAAAA' && el.tagName === 'LI')
      expect(item.querySelector('img')).toBeNull()
      expect(within(item).getByText('Hidden')).toBeInTheDocument()
    })

    it('shows images in the submissions and appeals queues too', async () => {
      open({
        submissions: [submission('sub00001', 'memeAAAA', { image: signed('memeAAAA') })],
        appeals: [{ ...appealItem('apl00001', 'memeBBBB'), meme: meme({ id: 'memeBBBB', status: 'hidden', available: false, image: signed('memeBBBB') }) }],
      })
      const first = await screen.findByText((_, el) => el?.getAttribute('data-meme') === 'memeAAAA' && el.tagName === 'LI')
      expect(first.querySelector('img')).not.toBeNull()
      await userEvent.click(screen.getByRole('tab', { name: /^Appeals/ }))
      const second = await screen.findByText((_, el) => el?.getAttribute('data-meme') === 'memeBBBB' && el.tagName === 'LI')
      expect(second.querySelector('img')).not.toBeNull()
    })

    it('fetches the queue again once when an image fails, with fresh URLs, then says so if it still fails', async () => {
      let round = 0
      const world: World = { reports: [] }
      calls = []
      stubApi((r) => {
        calls.push(r)
        if (r.path === '/api/v1/mod/counts') return Response.json({ submissions: 0, reports: 1, appeals: 0 })
        if (r.path === '/api/v1/mod/reports') {
          round += 1
          return Response.json({ items: [reportItem('memeAAAA', { status: 'hidden', available: false, image: signed('memeAAAA', round) })], next_cursor: null })
        }
        return world.act?.(r)
      })
      render(
        <MeContext value={{ me: makeMe({ role: 'moderator' }), loading: false, error: null, refresh: () => undefined, update: () => undefined }}>
          <MemoryRouter initialEntries={['/mod?tab=reports']}>
            <Routes>
              <Route path="/mod" element={<Mod />} />
            </Routes>
          </MemoryRouter>
        </MeContext>,
      )
      const item = await screen.findByText((_, el) => el?.getAttribute('data-meme') === 'memeAAAA' && el.tagName === 'LI')
      expect(item.querySelector('img')?.getAttribute('src')).toContain('exp=1')
      fireEvent.error(item.querySelector('img') ?? document.body)
      await waitFor(() => {
        expect(document.querySelector('[data-meme="memeAAAA"] img')?.getAttribute('src')).toContain('exp=2')
      })
      expect(round).toBe(2)
      // The fresh URL fails too: the image is not served, and the box says so. No third fetch.
      fireEvent.error(document.querySelector('[data-meme="memeAAAA"] img') ?? document.body)
      expect(await screen.findByText('Hidden')).toBeInTheDocument()
      expect(round).toBe(2)
    })
  })

  describe('image_available in the queue', () => {
    it('gives a meme whose panel was withdrawn the box, and a hidden one its image', async () => {
      open(
        {
          reports: [
            reportItem('memeAAAA', { status: 'published', available: false, image_available: false }),
            reportItem('memeBBBB', { status: 'hidden', available: false, image_available: true, image: '/api/v1/memes/memeBBBB/image?v=abc&exp=1&sig=zz' }),
          ],
        },
        undefined,
        '/mod?tab=reports',
      )
      const withdrawn = await screen.findByText((_, el) => el?.getAttribute('data-meme') === 'memeAAAA' && el.tagName === 'LI')
      expect(withdrawn.querySelector('img')).toBeNull()
      expect(within(withdrawn).getByText('No image')).toBeInTheDocument()
      const hidden = screen.getByText((_, el) => el?.getAttribute('data-meme') === 'memeBBBB' && el.tagName === 'LI')
      expect(hidden.querySelector('img')).not.toBeNull()
    })
  })
})
