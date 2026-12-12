import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { MemeDetail } from '../api/saved'
import { problem, stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { setAuth } from '../test/auth0'
import { Meme } from './Meme'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

const base: MemeDetail = {
  id: 'meme0001',
  image: '/api/v1/memes/meme0001/image?v=abc',
  width: 1500,
  height: 1000,
  source: { id: 'Pnl_0001', title: 'Mutt and Jeff', artist: 'Bud Fisher', circa_year: 1924, source_url: 'https://example.org/strip' },
  content: { version: 2, areas: [{ area_id: 'a1', text: 'Any experience?' }], added: [{ kind: 'box', style: 'blend', box: [0, 0, 1, 1], text: 'Nope' }] },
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
  mine: false,
  status: 'published',
  hidden_reason: null,
  created_at: '2026-12-10T10:00:00Z',
}

function Where() {
  const location = useLocation()
  return <p>{`at ${location.pathname}`}</p>
}

let calls: Recorded[]

function open(meme: MemeDetail | Response, state?: unknown, extra: (r: Recorded) => Response | undefined = () => undefined) {
  calls = []
  stubApi((r) => {
    calls.push(r)
    if (r.method === 'GET' && r.path === '/api/v1/memes/meme0001') return meme instanceof Response ? meme : Response.json(meme)
    return extra(r)
  })
  return render(
    <MemoryRouter initialEntries={[{ pathname: '/m/meme0001', state }]}>
      <Routes>
        <Route path="/m/:id" element={<Meme />} />
        <Route path="/account/memes" element={<Where />} />
        <Route path="*" element={<Where />} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('Meme page', () => {
  beforeEach(() => {
    setAuth()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the image at three widths, eagerly, with its size and credit', async () => {
    open(base)
    const img = await screen.findByRole('img', { name: 'Mutt and Jeff: Any experience? / Nope' })
    expect(img).toHaveAttribute('width', '1500')
    expect(img).toHaveAttribute('height', '1000')
    expect(img).toHaveAttribute('loading', 'eager')
    expect(img).toHaveAttribute('fetchpriority', 'high')
    const srcset = img.getAttribute('srcset') ?? ''
    expect(srcset).toContain('/api/v1/memes/meme0001/image?v=abc&w=480 480w')
    expect(srcset).toContain('/api/v1/memes/meme0001/image?v=abc&w=960 960w')
    expect(srcset).toContain('/api/v1/memes/meme0001/image?v=abc&w=1200 1200w')
    expect(srcset).not.toMatch(/image\?v=abc \d+w/)
    expect(img).toHaveAttribute('sizes', '(min-width: 752px) 720px, calc(100vw - 32px)')
    expect(img).toHaveAttribute('src', '/api/v1/memes/meme0001/image?v=abc&w=960')
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Meme by @ada')
    expect(screen.getByText(/Bud Fisher, 1924/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Source' })).toHaveAttribute('href', 'https://example.org/strip')
    await waitFor(() => {
      expect(document.title).toBe('Meme by @ada | yoububl')
    })
  })

  it('links Remix to the builder with the meme to start from', async () => {
    open(base)
    expect(await screen.findByRole('link', { name: 'Remix' })).toHaveAttribute('href', '/make/Pnl_0001?from=meme0001')
  })

  it('links to the original meme of a remix', async () => {
    open({ ...base, parent_id: 'orig0001' })
    expect(await screen.findByRole('link', { name: 'Original meme' })).toHaveAttribute('href', '/m/orig0001')
  })

  it('waits for sign-in to settle before asking, so the author sees their own meme', () => {
    setAuth({ isLoading: true })
    open(base)
    expect(screen.getByRole('status')).toHaveTextContent('Loading meme')
    expect(calls.filter((c) => c.path === '/api/v1/memes/meme0001')).toHaveLength(0)
  })

  it('shows the not found page for a meme that is gone', async () => {
    open(problem(404, 'not_found', 'x'))
    expect(await screen.findByRole('heading', { level: 1, name: 'Page not found' })).toBeInTheDocument()
  })

  it('says so when the server fails', async () => {
    open(problem(500, 'internal', 'x'))
    expect(await screen.findByText('The meme did not load')).toBeInTheDocument()
  })

  describe('signed out', () => {
    it('has Share and Remix but no Report and no Delete', async () => {
      open(base)
      await screen.findByRole('img')
      expect(screen.getByRole('button', { name: 'Share' })).toHaveAttribute('aria-expanded', 'false')
      expect(screen.queryByRole('button', { name: 'Report' })).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Delete' })).not.toBeInTheDocument()
      expect(screen.queryByRole('region', { name: 'Share' })).not.toBeInTheDocument()
    })

    it('opens the share sheet on Share and closes it again', async () => {
      open(base)
      await userEvent.click(await screen.findByRole('button', { name: 'Share', expanded: false }))
      const sheet = screen.getByRole('region', { name: 'Share' })
      expect(within(sheet).getByRole('button', { name: 'Copy link' })).toBeInTheDocument()
      await userEvent.click(screen.getByRole('button', { name: 'Share', expanded: true }))
      expect(screen.queryByRole('region', { name: 'Share' })).not.toBeInTheDocument()
    })
  })

  it('opens the share sheet, focused, when a save sent the author here', async () => {
    setAuth({ isAuthenticated: true })
    open({ ...base, mine: true }, { share: true })
    const sheet = await screen.findByRole('region', { name: 'Share' })
    await waitFor(() => {
      expect(within(sheet).getByRole('button', { name: 'Copy link' })).toHaveFocus()
    })
  })

  describe('signed in, not the author', () => {
    beforeEach(() => {
      setAuth({ isAuthenticated: true })
    })

    it('offers Report, not Delete, and opens the form in place', async () => {
      open(base)
      await userEvent.click(await screen.findByRole('button', { name: 'Report' }))
      expect(screen.getByRole('form', { name: 'Report this meme' })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Delete' })).not.toBeInTheDocument()
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })

    it('returns focus to Report when the form is cancelled', async () => {
      open(base)
      await userEvent.click(await screen.findByRole('button', { name: 'Report' }))
      await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'Report' })).toHaveFocus()
      })
    })

    it('sends the report and shows the refusal for a new account', async () => {
      open(base, undefined, (r) => (r.path === '/api/v1/memes/meme0001/reports' ? problem(403, 'account_too_new', 'x') : undefined))
      await userEvent.click(await screen.findByRole('button', { name: 'Report' }))
      await userEvent.click(screen.getByRole('radio', { name: 'Spam' }))
      await userEvent.click(screen.getByRole('button', { name: 'Send report' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('24 hours old')
    })

    it('sends the report once the account is old enough', async () => {
      open(base, undefined, (r) => (r.path === '/api/v1/memes/meme0001/reports' ? new Response(null, { status: 204 }) : undefined))
      await userEvent.click(await screen.findByRole('button', { name: 'Report' }))
      await userEvent.click(screen.getByRole('radio', { name: 'Hateful' }))
      await userEvent.click(screen.getByRole('button', { name: 'Send report' }))
      expect(await screen.findByText('Report sent. A moderator will look at this meme.')).toBeInTheDocument()
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ reason: 'hateful' })
    })
  })

  describe('the author', () => {
    beforeEach(() => {
      setAuth({ isAuthenticated: true })
    })

    it('has Share and Remix for an available meme', async () => {
      open({ ...base, mine: true })
      expect(await screen.findByRole('button', { name: 'Share' })).toBeInTheDocument()
      expect(screen.getByRole('link', { name: 'Remix' })).toBeInTheDocument()
      expect(screen.queryByText(/no longer available/)).not.toBeInTheDocument()
    })

    it('has Delete and no Report', async () => {
      open({ ...base, mine: true })
      await screen.findByRole('img')
      expect(screen.getByRole('button', { name: 'Delete' })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Report' })).not.toBeInTheDocument()
    })

    it('confirms in place before deleting, then goes to My memes', async () => {
      open({ ...base, mine: true }, undefined, (r) => (r.method === 'DELETE' ? new Response(null, { status: 204 }) : undefined))
      await userEvent.click(await screen.findByRole('button', { name: 'Delete' }))
      expect(screen.getByText('Delete this meme? Its link stops working.')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus()
      expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
      await userEvent.click(screen.getByRole('button', { name: 'Delete meme' }))
      expect(await screen.findByText('at /account/memes')).toBeInTheDocument()
      expect(calls.find((c) => c.method === 'DELETE')?.path).toBe('/api/v1/memes/meme0001')
    })

    it('keeps the meme when the confirmation is cancelled', async () => {
      open({ ...base, mine: true })
      await userEvent.click(await screen.findByRole('button', { name: 'Delete' }))
      await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
      expect(screen.getByRole('button', { name: 'Delete' })).toHaveFocus()
      expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
    })

    it('shows a failed delete and stays', async () => {
      open({ ...base, mine: true }, undefined, (r) => (r.method === 'DELETE' ? problem(500, 'internal', 'x') : undefined))
      await userEvent.click(await screen.findByRole('button', { name: 'Delete' }))
      await userEvent.click(screen.getByRole('button', { name: 'Delete meme' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('could not be deleted')
      expect(screen.getByRole('button', { name: 'Delete meme' })).toBeEnabled()
    })

    it('explains a hidden meme that has no image, and shows no share sheet or report', async () => {
      open({ ...base, mine: true, status: 'hidden', hidden_reason: 'reports', available: false, image_available: false })
      expect(await screen.findByText(/^Hidden\. Other people reported it/)).toBeInTheDocument()
      expect(screen.queryByRole('img', { name: /Mutt and Jeff/ })).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Share' })).not.toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Delete' })).toBeInTheDocument()
    })

    it('says the panel is gone and offers only Delete when a published meme is not available', async () => {
      open({ ...base, mine: true, available: false, image_available: false })
      expect(await screen.findByText('The panel this meme was made from is no longer available.')).toBeInTheDocument()
      expect(screen.queryByRole('img', { name: /Mutt and Jeff/ })).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Share' })).not.toBeInTheDocument()
      expect(screen.queryByRole('link', { name: 'Remix' })).not.toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Delete' })).toBeInTheDocument()
    })

    it('does not open the share sheet for an unavailable meme, even from a save', async () => {
      open({ ...base, mine: true, available: false }, { share: true })
      await screen.findByText(/no longer available/)
      expect(screen.queryByRole('region', { name: 'Share' })).not.toBeInTheDocument()
    })

    it('shows the moderation notice with Appeal for the author of a hidden meme, in place of the plain note', async () => {
      open({
        ...base,
        mine: true,
        status: 'hidden',
        hidden_reason: 'reports',
        available: false,
        moderation: { action: 'hide', action_id: 'act00001', reason: 'Not suitable.', at: '2026-12-10T09:00:00Z', appeal: null, can_appeal: true },
      })
      expect(await screen.findByText('Hidden by a moderator. Not suitable.')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Appeal' })).toBeInTheDocument()
      expect(screen.queryByText(/^Hidden\. Other people reported it/)).not.toBeInTheDocument()
    })

    it('sends an appeal from the meme page and shows it as pending', async () => {
      open(
        {
          ...base,
        mine: true,
          status: 'removed',
          available: false,
          moderation: { action: 'remove', action_id: 'act00001', reason: 'Breaks the rules.', at: '2026-12-10T09:00:00Z', appeal: null, can_appeal: true },
        },
        undefined,
        (r) =>
          r.method === 'POST' && r.path.endsWith('/appeal')
            ? Response.json({ status: 'pending', decision_reason: null, created_at: '2026-12-10T10:00:00Z' }, { status: 201 })
            : undefined,
      )
      await userEvent.click(await screen.findByRole('button', { name: 'Appeal' }))
      await userEvent.type(screen.getByLabelText('Note for the moderator'), 'It was a joke.')
      await userEvent.click(screen.getByRole('button', { name: 'Send appeal' }))
      expect(await screen.findByText(/A moderator will decide\./)).toBeInTheDocument()
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ action_id: 'act00001', note: 'It was a joke.' })
    })

    it('on a superseded decision refetches the meme, says the decision changed, and offers the appeal for the newer one', async () => {
      const served = {
        ...base,
        mine: true,
        status: 'hidden',
        available: false,
        moderation: { action: 'hide', action_id: 'act00001', reason: 'Not suitable.', at: '2026-12-10T09:00:00Z', appeal: null, can_appeal: true },
      } as MemeDetail
      open(served, undefined, (r) => {
        if (!(r.method === 'POST' && r.path.endsWith('/appeal'))) return undefined
        // A moderator replaced the decision before the appeal arrived.
        served.status = 'removed'
        served.moderation = { action: 'remove', action_id: 'act00002', reason: 'Breaks the rules.', at: '2026-12-10T09:30:00Z', appeal: null, can_appeal: true }
        return Response.json({ status: 409, code: 'stale', state: 'superseded' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } })
      })
      await userEvent.click(await screen.findByRole('button', { name: 'Appeal' }))
      await userEvent.type(screen.getByLabelText('Note for the moderator'), 'About the first decision.')
      await userEvent.click(screen.getByRole('button', { name: 'Send appeal' }))
      // The newer decision and its reason are on screen, with why.
      expect(await screen.findByText('Removed by a moderator. Breaks the rules.')).toBeInTheDocument()
      expect(screen.getByText(/A moderator has changed this decision since you opened the page/)).toBeInTheDocument()
      // Appealing again names the newer action.
      await userEvent.click(screen.getByRole('button', { name: 'Appeal' }))
      await userEvent.type(screen.getByLabelText('Note for the moderator'), 'About the new one.')
      served.moderation = { ...served.moderation, appeal: null } as NonNullable<MemeDetail['moderation']>
      await userEvent.click(screen.getByRole('button', { name: 'Send appeal' }))
      await waitFor(() => {
        expect(calls.filter((c) => c.method === 'POST' && c.path.endsWith('/appeal')).map((c) => c.body)).toEqual([
          { action_id: 'act00001', note: 'About the first decision.' },
          { action_id: 'act00002', note: 'About the new one.' },
        ])
      })
    })

    it('shows the decision of an appeal that was upheld', async () => {
      open({
        ...base,
        mine: true,
        status: 'hidden',
        available: false,
        moderation: {
          action: 'hide',
          action_id: 'act00001',
          reason: 'Not suitable.',
          at: '2026-12-10T09:00:00Z',
          appeal: { status: 'upheld', decision_reason: 'The rules are clear.', created_at: '2026-12-10T10:00:00Z' },
          can_appeal: false,
        },
      })
      expect(await screen.findByText('Appeal decided: the decision stands. The rules are clear.')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Appeal' })).not.toBeInTheDocument()
    })

    it('explains a removed meme', async () => {
      open({ ...base, mine: true, status: 'removed', hidden_reason: 'A moderator removed it.', available: false })
      expect(await screen.findByText('Removed. A moderator removed it.')).toBeInTheDocument()
    })
  })

  describe('a board meme', () => {
    const inBoard = { ...base, board: { id: 'brd00001', name: 'Friday strips' }, image: '/api/v1/memes/meme0001/image?v=abc&exp=1&sig=zz' } as MemeDetail

    beforeEach(() => {
      setAuth({ isAuthenticated: true })
    })
    afterEach(() => {
      Reflect.deleteProperty(navigator, 'share')
      vi.useRealTimers()
      vi.restoreAllMocks()
    })

    it('links to its board and uses the signed image URLs', async () => {
      open(inBoard)
      const img = await screen.findByRole('img', { name: /Mutt and Jeff/ })
      expect(screen.getByRole('link', { name: 'Friday strips' })).toHaveAttribute('href', '/b/brd00001')
      expect(img.getAttribute('src')).toBe('/api/v1/memes/meme0001/image?v=abc&exp=1&sig=zz&w=960')
      expect(img.getAttribute('srcset')).toContain('&exp=1&sig=zz&w=480 480w')
    })

    it('has Remix, Report and Download, and a Copy link with the members-only note, but no system share button', async () => {
      Object.defineProperty(navigator, 'share', { value: vi.fn(), configurable: true, writable: true })
      open(inBoard)
      await userEvent.click(await screen.findByRole('button', { name: 'Share', expanded: false }))
      const sheet = screen.getByRole('region', { name: 'Share' })
      expect(within(sheet).getByRole('button', { name: 'Copy link' })).toBeInTheDocument()
      expect(within(sheet).getByRole('link', { name: 'Download' })).toBeInTheDocument()
      expect(within(sheet).getByText('Only members of Friday strips can open this link.')).toBeInTheDocument()
      expect(within(sheet).queryByRole('button', { name: 'Share with an app' })).not.toBeInTheDocument()
      expect(screen.getByRole('link', { name: 'Remix' })).toHaveAttribute('href', '/make/Pnl_0001?from=meme0001')
      expect(screen.getByRole('button', { name: 'Report' })).toBeInTheDocument()
    })

    it('keeps the system share button for a link meme', async () => {
      Object.defineProperty(navigator, 'share', { value: vi.fn(), configurable: true, writable: true })
      open(base)
      await userEvent.click(await screen.findByRole('button', { name: 'Share', expanded: false }))
      expect(screen.getByRole('button', { name: 'Share with an app' })).toBeInTheDocument()
      expect(screen.queryByText(/Only members of/)).not.toBeInTheDocument()
    })

    it('asks for the meme again once when its image fails to load', async () => {
      open(inBoard)
      const img = await screen.findByRole('img', { name: /Mutt and Jeff/ })
      const gets = () => calls.filter((c) => c.method === 'GET' && c.path === '/api/v1/memes/meme0001').length
      expect(gets()).toBe(1)
      fireEvent.error(img)
      await waitFor(() => {
        expect(gets()).toBe(2)
      })
      fireEvent.error(img)
      fireEvent.error(img)
      // Still two: a second failure does not loop.
      expect(gets()).toBe(2)
    })

    it('asks again when the window returns after five minutes, and keeps the meme on screen meanwhile', async () => {
      open(inBoard)
      await screen.findByRole('img', { name: /Mutt and Jeff/ })
      const gets = () => calls.filter((c) => c.method === 'GET' && c.path === '/api/v1/memes/meme0001').length
      // Let the page's effects (the window listeners) settle before the window is left.
      await act(async () => {
        await Promise.resolve()
      })
      // Only the clock is moved: timers and the network keep running for real.
      const left = Date.now()
      const clock = vi.spyOn(Date, 'now').mockReturnValue(left)
      act(() => {
        window.dispatchEvent(new Event('blur'))
      })
      clock.mockReturnValue(left + 5 * 60 * 1000)
      act(() => {
        window.dispatchEvent(new Event('focus'))
      })
      await waitFor(() => {
        expect(gets()).toBe(2)
      })
      expect(screen.getByRole('img', { name: /Mutt and Jeff/ })).toBeInTheDocument()
    })

    it('refetches the meme when Download is used on an expired signed URL, and downloads from the fresh one', async () => {
      const started: string[] = []
      vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
        started.push(this.getAttribute('href') ?? '')
      })
      const fresh = `/api/v1/memes/meme0001/image?v=abc&exp=${String(Math.floor(Date.now() / 1000) + 600)}&sig=new`
      // The server answers with a new signed URL from now on.
      const served = { ...inBoard }
      open(served)
      await screen.findByRole('img', { name: /Mutt and Jeff/ })
      served.image = fresh
      await userEvent.click(await screen.findByRole('button', { name: 'Share', expanded: false }))
      await userEvent.click(screen.getByRole('link', { name: 'Download' }))
      await waitFor(() => {
        expect(started).toEqual([fresh])
      })
      expect(calls.filter((c) => c.method === 'GET' && c.path === '/api/v1/memes/meme0001')).toHaveLength(2)
    })

    it('does not refetch a link meme on image error', async () => {
      open(base)
      const img = await screen.findByRole('img', { name: /Mutt and Jeff/ })
      fireEvent.error(img)
      expect(calls.filter((c) => c.path === '/api/v1/memes/meme0001')).toHaveLength(1)
    })
  })

  describe('Funnies', () => {
    const inFunnies = { ...base, featured: true, likes: 5 } as MemeDetail

    it('shows a like button with the count on a Funnies meme', async () => {
      setAuth({ isAuthenticated: true })
      open({ ...inFunnies, liked: true })
      const heart = await screen.findByRole('button', { name: 'Like, 5 likes' })
      expect(heart).toHaveAttribute('aria-pressed', 'true')
    })

    it('shows no like on a meme that is not in Funnies', async () => {
      open(base)
      await screen.findByRole('img', { name: /Mutt and Jeff/ })
      expect(screen.queryByRole('button', { name: /^Like/ })).not.toBeInTheDocument()
      expect(screen.queryByRole('img', { name: /likes?$/ })).not.toBeInTheDocument()
    })

    it("on the author's own Funnies meme shows the count and no button", async () => {
      setAuth({ isAuthenticated: true })
      open({ ...inFunnies, mine: true })
      expect(await screen.findByRole('img', { name: '5 likes' })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: /^Like/ })).not.toBeInTheDocument()
    })

    it('signed out, the heart starts sign-in', async () => {
      const auth = setAuth()
      open(inFunnies)
      await userEvent.click(await screen.findByRole('button', { name: 'Like, 5 likes' }))
      expect(auth.loginWithRedirect).toHaveBeenCalledTimes(1)
    })

    describe('Submit to Funnies', () => {
      const mine = { ...base, mine: true } as MemeDetail
      beforeEach(() => {
        setAuth({ isAuthenticated: true })
      })

      it('is offered to the author of a published link meme', async () => {
        open(mine)
        expect(await screen.findByRole('button', { name: 'Submit to Funnies' })).toBeInTheDocument()
      })

      it('shows each state in words and then offers nothing', async () => {
        open({ ...mine, submission: { status: 'pending', reason: null, created_at: 'x' } })
        expect(await screen.findByText('In review for Funnies')).toBeInTheDocument()
        expect(screen.queryByRole('button', { name: 'Submit to Funnies' })).not.toBeInTheDocument()
      })

      it('says why a submission was not accepted', async () => {
        open({ ...mine, submission: { status: 'rejected', reason: 'A repost.', created_at: 'x' } })
        expect(await screen.findByText('Not accepted for Funnies: A repost.')).toBeInTheDocument()
      })

      it('says In Funnies once the meme is featured', async () => {
        open({ ...mine, featured: true })
        expect(await screen.findByText('In Funnies')).toBeInTheDocument()
        expect(screen.queryByRole('button', { name: 'Submit to Funnies' })).not.toBeInTheDocument()
      })

      it('submits through an inline confirm and shows the new state without a reload', async () => {
        open(mine, undefined, (r) =>
          r.method === 'POST' && r.path.endsWith('/submission')
            ? Response.json({ status: 'pending', reason: null, created_at: 'x' }, { status: 201 })
            : undefined,
        )
        await userEvent.click(await screen.findByRole('button', { name: 'Submit to Funnies' }))
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
        await userEvent.click(screen.getByRole('button', { name: 'Submit meme' }))
        expect(await screen.findByText('In review for Funnies')).toBeInTheDocument()
      })

      it('shows the reason when the account is too new', async () => {
        open(mine, undefined, (r) => (r.path.endsWith('/submission') ? problem(403, 'account_too_new', 'x') : undefined))
        await userEvent.click(await screen.findByRole('button', { name: 'Submit to Funnies' }))
        await userEvent.click(screen.getByRole('button', { name: 'Submit meme' }))
        expect(await screen.findByRole('alert')).toHaveTextContent('24 hours old')
      })

      it('fetches the meme again when the server says it was already submitted, so the page shows the state', async () => {
        const served = { ...mine }
        open(served, undefined, (r) => {
          if (!r.path.endsWith('/submission')) return undefined
          // Another tab submitted it first.
          served.submission = { status: 'pending', reason: null, created_at: 'x' }
          return problem(409, 'already_submitted', 'x')
        })
        await userEvent.click(await screen.findByRole('button', { name: 'Submit to Funnies' }))
        await userEvent.click(screen.getByRole('button', { name: 'Submit meme' }))
        expect(await screen.findByText('In review for Funnies')).toBeInTheDocument()
      })

      it('is never offered for a board meme', async () => {
        open({ ...mine, board: { id: 'brd00001', name: 'Friday strips' } })
        await screen.findByRole('img', { name: /Mutt and Jeff/ })
        expect(screen.queryByRole('button', { name: 'Submit to Funnies' })).not.toBeInTheDocument()
        expect(screen.queryByText(/Funnies/)).not.toBeInTheDocument()
      })

      it("is not offered on someone else's meme", async () => {
        open(base)
        await screen.findByRole('img', { name: /Mutt and Jeff/ })
        expect(screen.queryByRole('button', { name: 'Submit to Funnies' })).not.toBeInTheDocument()
      })

      it('is not offered for a meme that is hidden or whose panel is gone', async () => {
        open({ ...mine, status: 'hidden', hidden_reason: 'reports', available: false })
        await screen.findByText(/^Hidden\./)
        expect(screen.queryByRole('button', { name: 'Submit to Funnies' })).not.toBeInTheDocument()
      })
    })
  })

  describe('a hidden or removed meme with a signed image', () => {
    const signed = '/api/v1/memes/meme0001/image?v=abc&exp=1&sig=zz'
    const hidden = {
      ...base,
      mine: true,
      status: 'hidden',
      available: false,
      image: signed,
      moderation: { action: 'hide', action_id: 'act00001', reason: 'Not suitable.', at: '2026-12-10T09:00:00Z', appeal: null, can_appeal: true },
    } as MemeDetail

    beforeEach(() => {
      setAuth({ isAuthenticated: true })
    })

    it('shows the image beside the notice to its author, with no Share, Remix or Report', async () => {
      open(hidden)
      const img = await screen.findByRole('img', { name: /Mutt and Jeff/ })
      expect(img.getAttribute('src')).toContain('&sig=zz&w=960')
      expect(screen.getByText('Hidden by a moderator. Not suitable.')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Share' })).not.toBeInTheDocument()
      expect(screen.queryByRole('link', { name: 'Remix' })).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Report' })).not.toBeInTheDocument()
    })

    it('asks for the meme again once when its signed image fails', async () => {
      open(hidden)
      const img = await screen.findByRole('img', { name: /Mutt and Jeff/ })
      const gets = () => calls.filter((c) => c.method === 'GET' && c.path === '/api/v1/memes/meme0001').length
      fireEvent.error(img)
      await waitFor(() => {
        expect(gets()).toBe(2)
      })
      fireEvent.error(img)
      expect(gets()).toBe(2)
    })
  })

  describe('image_available', () => {
    it('decides the image, not the meme\'s availability or the shape of the URL', async () => {
      // Hidden, not available to everyone, but the author can fetch the image: it shows.
      open({ ...base, mine: true, status: 'hidden', available: false, image_available: true, image: '/api/v1/memes/meme0001/image?v=abc&exp=1&sig=zz' })
      expect(await screen.findByRole('img', { name: /Mutt and Jeff/ })).toBeInTheDocument()
    })

    it('shows no image when the server says it cannot be fetched, even for a public-looking URL', async () => {
      setAuth({ isAuthenticated: true })
      open({ ...base, mine: true, available: false, image_available: false })
      await screen.findByText('The panel this meme was made from is no longer available.')
      expect(screen.queryByRole('img', { name: /Mutt and Jeff/ })).not.toBeInTheDocument()
    })
  })
})
