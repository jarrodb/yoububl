import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Link, MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { MemeDetail } from '../api/saved'
import type { AddedBubble, LetteredArea } from '../render/protocol'
import { board as boardOf } from '../test/fixtures'
import { problem, stubApi } from '../test/api'
import type { Recorded } from '../test/api'
import { setAuth } from '../test/auth0'
import type { FakeAuth } from '../test/auth0'
import { Builder } from './Builder'
import { peekDraft, stashDraft } from './builder/draft'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

const mocks = vi.hoisted(() => ({
  letter: vi.fn<(id: number, texts: string[], added: AddedBubble[]) => Promise<{ rgba: Uint8ClampedArray; areas: LetteredArea[] }>>(),
}))

vi.mock('../render/renderer', () => ({
  Renderer: class {
    prepare() {
      return Promise.resolve({ id: 1, areas: [{ box: [0.1, 0.1, 0.4, 0.3], leak: false }] })
    }
    letter(id: number, texts: string[], added: AddedBubble[]) {
      return mocks.letter(id, texts, added)
    }
    release() {
      return undefined
    }
    terminate() {
      return undefined
    }
  },
}))

const source = {
  id: 'abcd1234',
  title: 'Mutt and Jeff',
  artist: 'Bud Fisher',
  circa_year: 1922,
  rights: 'public_domain',
  source_url: '',
  width: 640,
  height: 480,
  image: '/api/v1/sources/abcd1234/image',
  thumb: '/api/v1/sources/abcd1234/thumb',
  areas: [{ id: 'a1', kind: 'speech', order: 0, seed: [0.2, 0.2], tolerance: 10 }],
}

const saved: MemeDetail = {
  id: 'meme0001',
  image: '/api/v1/memes/meme0001/image?v=abc',
  width: 640,
  height: 480,
  source: { id: 'abcd1234', title: 'Mutt and Jeff', artist: 'Bud Fisher', circa_year: 1922, source_url: '' },
  content: { version: 2, areas: [{ area_id: 'a1', text: 'hello' }], added: [] },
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
  status: 'published',
  hidden_reason: null,
  created_at: '2026-12-10T10:00:00Z',
}

function Landing() {
  const location = useLocation()
  return <p>{`landed ${location.pathname} ${JSON.stringify(location.state)}`}</p>
}

function overflow(area: number): Response {
  return Response.json(
    { type: 'x', title: 'text_overflow', status: 422, code: 'text_overflow', detail: 'A line does not fit.', area },
    { status: 422, headers: { 'Content-Type': 'application/problem+json' } },
  )
}

let auth: FakeAuth
let posts: Recorded[]
// When set, a save waits on it before the server answers.
let gate: Promise<void> | null = null

function open(path = '/make/abcd1234', answer: (r: Recorded) => Response | undefined = () => undefined) {
  posts = []
  stubApi((r) => {
    if (r.path === '/api/v1/sources/abcd1234') return Response.json(source)
    if (r.method === 'POST' && r.path === '/api/v1/memes') {
      posts.push(r)
      return answer(r) ?? Response.json(saved, { status: 201 })
    }
    return r.path.startsWith('/api/v1/memes/') || r.path === '/api/v1/me/boards' ? answer(r) : undefined
  })
  const inner = fetch
  // The panel image is fetched by path; the API stub reads Request objects.
  vi.stubGlobal('fetch', async (input: string | Request) => {
    if (typeof input === 'string') return new Response('png')
    if (input.method === 'POST' && gate) await gate
    return inner(input)
  })
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route
          path="/make/:id"
          element={
            <>
              <Link to="/make/abcd1234?from=parent01">go remix</Link>
              <Builder />
            </>
          }
        />
        <Route path="/m/:id" element={<Landing />} />
      </Routes>
    </MemoryRouter>,
  )
}

async function ready() {
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Cover' })).toBeEnabled()
  })
}

async function typeLine(text: string) {
  await userEvent.type(screen.getByLabelText('Bubble 1', { selector: 'textarea' }), text)
}

describe('Builder save and share', () => {
  beforeEach(() => {
    sessionStorage.clear()
    gate = null
    auth = setAuth({ isAuthenticated: true })
    vi.stubGlobal('createImageBitmap', () => Promise.resolve({ width: 640, height: 480 }))
    vi.stubGlobal(
      'OffscreenCanvas',
      class {
        getContext() {
          return { drawImage: () => undefined, getImageData: () => ({ data: new Uint8ClampedArray(4), width: 640, height: 480 }) }
        }
      },
    )
    vi.stubGlobal(
      'ImageData',
      class {
        constructor(public data: Uint8ClampedArray) {}
      },
    )
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ putImageData: () => undefined } as unknown as CanvasRenderingContext2D)
    mocks.letter.mockReset()
    mocks.letter.mockImplementation((_id, _texts, added) =>
      Promise.resolve({ rgba: new Uint8ClampedArray(4), areas: [{ size: 12, lines: null, overflow: false, leak: false }, ...added.map(() => ({ size: 12, lines: null, overflow: false, leak: false }))] }),
    )
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('saves the lines and lands on the meme with the share sheet to open', async () => {
    open()
    await ready()
    expect(screen.getByRole('button', { name: 'Save and share' })).toBeDisabled()
    await typeLine('hello')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    expect(await screen.findByText(/^landed \/m\/meme0001/)).toHaveTextContent('{"share":true}')
    expect(posts).toHaveLength(1)
    expect(posts[0]?.body).toMatchObject({
      source_id: 'abcd1234',
      content: { version: 2, areas: [{ area_id: 'a1', text: 'hello' }], added: [] },
    })
    expect(posts[0]?.body).not.toHaveProperty('parent_id')
    expect(posts[0]?.body).toHaveProperty('idempotency_key', expect.stringMatching(/^[0-9a-f-]{36}$/))
  })

  it('locks the editor while a save is pending, then lands', async () => {
    let release: () => void = () => undefined
    gate = new Promise<void>((resolve) => {
      release = resolve
    })
    open()
    await ready()
    await userEvent.click(screen.getByRole('button', { name: 'Box' }))
    await typeLine('hello')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))

    const save = screen.getByRole('button', { name: 'Saving' })
    expect(save).toBeDisabled()
    expect(screen.getByRole('status')).toHaveTextContent('Saving your meme')
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toBeDisabled()
    expect(screen.getByLabelText('Added bubble 1', { selector: 'textarea' })).toBeDisabled()
    for (const name of ['Balloon', 'Box', 'Cover']) {
      expect(screen.getByRole('button', { name })).toBeDisabled()
    }
    expect(screen.getByRole('radio', { name: 'Oval' })).toBeDisabled()
    expect(screen.getByRole('switch', { name: 'Tail' })).toBeDisabled()
    // The panel with its bubble handles cannot be dragged or keyboard moved.
    expect(screen.getByRole('button', { name: 'Added bubble 1' }).closest('[inert]')).not.toBeNull()

    release()
    await screen.findByText(/^landed/)
    expect(posts).toHaveLength(1)
  })

  it('unlocks the fields and focuses the full bubble after a refused save', async () => {
    open('/make/abcd1234', () => overflow(0))
    await ready()
    await typeLine('far too long')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    await screen.findByRole('alert')
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toBeEnabled()
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveFocus()
    expect(screen.getByRole('button', { name: 'Balloon' }).closest('[inert]')).toBeNull()
  })

  it('sends added bubbles with the save', async () => {
    open()
    await ready()
    await userEvent.click(screen.getByRole('button', { name: 'Box' }))
    await userEvent.type(screen.getByLabelText('Added bubble 1', { selector: 'textarea' }), 'hey')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    await screen.findByText(/^landed/)
    expect(posts[0]?.body).toMatchObject({ content: { added: [{ kind: 'box', style: 'balloon', text: 'hey' }] } })
  })

  it('reuses the idempotency key for the same content and makes a new one after an edit', async () => {
    open('/make/abcd1234', () => problem(429, 'save_in_flight', 'busy'))
    await ready()
    await typeLine('hello')
    const save = screen.getByRole('button', { name: 'Save and share' })
    await userEvent.click(save)
    await screen.findByRole('alert')
    await userEvent.click(save)
    await waitFor(() => {
      expect(posts).toHaveLength(2)
    })
    await typeLine('!')
    await userEvent.click(save)
    await waitFor(() => {
      expect(posts).toHaveLength(3)
    })
    const keys = posts.map((p) => (p.body as { idempotency_key: string }).idempotency_key)
    expect(keys[0]).toBe(keys[1])
    expect(keys[2]).not.toBe(keys[0])
  })

  it('names the bubble that does not fit and focuses its field', async () => {
    open('/make/abcd1234', () => overflow(0))
    await ready()
    await typeLine('far too long')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Bubble 1 is full.')
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveFocus()
  })

  it('names an added bubble that does not fit', async () => {
    open('/make/abcd1234', () => overflow(1))
    await ready()
    await userEvent.click(screen.getByRole('button', { name: 'Balloon' }))
    await userEvent.type(screen.getByLabelText('Added bubble 1', { selector: 'textarea' }), 'long long long')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Added bubble 1 is full.')
    expect(screen.getByLabelText('Added bubble 1', { selector: 'textarea' })).toHaveFocus()
  })

  it.each([
    ['save_quota', 429, /as many memes as one day allows/],
    ['save_in_flight', 429, /still running/],
  ])('says what %s means', async (code, status, words) => {
    open('/make/abcd1234', () => problem(status, code, 'x'))
    await ready()
    await typeLine('hello')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(words)
    expect(screen.getByRole('button', { name: 'Save and share' })).toBeEnabled()
  })

  it('hides a refusal once the text changes', async () => {
    open('/make/abcd1234', () => problem(429, 'save_quota', 'x'))
    await ready()
    await typeLine('hello')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    await screen.findByRole('alert')
    await typeLine('!')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('retries once after the server says it is busy', async () => {
    let calls = 0
    open('/make/abcd1234', (r) => {
      if (r.method !== 'POST') return undefined
      calls += 1
      return calls === 1
        ? new Response(JSON.stringify({ status: 503, code: 'busy' }), { status: 503, headers: { 'Retry-After': '1', 'Content-Type': 'application/problem+json' } })
        : undefined
    })
    await ready()
    await typeLine('hello')
    vi.useFakeTimers({ shouldAdvanceTime: true })
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    await vi.advanceTimersByTimeAsync(1000)
    expect(await screen.findByText(/^landed/)).toBeInTheDocument()
    expect(posts).toHaveLength(2)
    expect((posts[0]?.body as { idempotency_key: string }).idempotency_key).toBe((posts[1]?.body as { idempotency_key: string }).idempotency_key)
  })

  it('stops after the retry when the server is still busy', async () => {
    open('/make/abcd1234', () => new Response(JSON.stringify({ status: 503, code: 'busy' }), { status: 503, headers: { 'Retry-After': '1', 'Content-Type': 'application/problem+json' } }))
    await ready()
    await typeLine('hello')
    vi.useFakeTimers({ shouldAdvanceTime: true })
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    await vi.advanceTimersByTimeAsync(1000)
    expect(await screen.findByRole('alert')).toHaveTextContent('The server is busy.')
    expect(posts).toHaveLength(2)
  })

  it('keeps the draft through sign-in when signed out', async () => {
    auth = setAuth()
    open()
    await ready()
    expect(screen.getByText(/Sign in to save and share/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cover' }))
    await userEvent.type(screen.getByLabelText('Added bubble 1', { selector: 'textarea' }), 'added')
    await typeLine('first')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    expect(auth.loginWithRedirect).toHaveBeenCalledWith({ appState: { returnTo: '/make/abcd1234' } })
    expect(posts).toHaveLength(0)
    const draft = peekDraft('abcd1234', null, null)
    expect(draft?.texts).toEqual(['first'])
    expect(draft?.from).toBeNull()
    expect(draft?.added).toMatchObject([{ kind: 'box', style: 'blend', text: 'added' }])
  })

  it('warns before sign-in when the browser cannot keep the draft, and signs in only on request', async () => {
    auth = setAuth()
    open()
    await ready()
    await typeLine('hello')
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('full', 'QuotaExceededError')
    })
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('cannot keep your draft through sign-in')
    expect(auth.loginWithRedirect).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Download a copy' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Sign in anyway' }))
    expect(auth.loginWithRedirect).toHaveBeenCalledWith({ appState: { returnTo: '/make/abcd1234' } })
  })

  it('does not warn when the draft is kept', async () => {
    auth = setAuth()
    open()
    await ready()
    await typeLine('hello')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    expect(auth.loginWithRedirect).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('button', { name: 'Sign in anyway' })).not.toBeInTheDocument()
  })

  it('restores the draft on return, keeps it across a remount, and removes it on save', async () => {
    stashDraft('abcd1234', {
      texts: ['kept line'],
      added: [{ id: 4, kind: 'oval', style: 'balloon', box: [0.1, 0.1, 0.4, 0.3], tail: [0.2, 0.5], text: 'kept bubble' }],
      parentId: 'parent01',
      from: 'other001', entry: null, board: null, boardLocked: false,
    })
    // A new account is sent to pick a handle and back: the builder mounts, leaves, and mounts again.
    const first = open('/make/abcd1234?from=other001')
    await ready()
    first.unmount()
    open('/make/abcd1234?from=other001')
    await ready()
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveValue('kept line')
    expect(screen.getByLabelText('Added bubble 1', { selector: 'textarea' })).toHaveValue('kept bubble')
    expect(peekDraft('abcd1234', 'other001', null)).not.toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    await screen.findByText(/^landed/)
    expect(posts[0]?.body).toMatchObject({ parent_id: 'parent01', content: { added: [{ text: 'kept bubble', tail: [0.2, 0.5] }] } })
    expect(peekDraft('abcd1234', 'other001', null)).toBeNull()
  })

  it('drops the draft once the person edits', async () => {
    stashDraft('abcd1234', { texts: ['kept line'], added: [], parentId: null, from: null, entry: null, board: null, boardLocked: false })
    open()
    await ready()
    expect(peekDraft('abcd1234', null, null)).not.toBeNull()
    await typeLine('!')
    expect(peekDraft('abcd1234', null, null)).toBeNull()
  })

  it('keeps the remix it was made for: a draft from another remix is ignored', async () => {
    const other: MemeDetail = {
      ...saved,
      id: 'parentBB',
      mine: false,
      content: { version: 2, areas: [{ area_id: 'a1', text: 'line of B' }], added: [] },
    }
    // Saved while remixing meme A; sign-in was cancelled; now Remix on meme B.
    stashDraft('abcd1234', { texts: ['line of A'], added: [], parentId: 'parentAA', from: 'parentAA', entry: null, board: null, boardLocked: false })
    open('/make/abcd1234?from=parentBB', (r) => (r.path === '/api/v1/memes/parentBB' ? Response.json(other) : undefined))
    await ready()
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveValue('line of B')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    await screen.findByText(/^landed/)
    expect(posts[0]?.body).toMatchObject({ parent_id: 'parentBB', content: { areas: [{ text: 'line of B' }] } })
  })

  it('ignores a remix draft on a blank panel, and a blank draft on a remix', async () => {
    stashDraft('abcd1234', { texts: ['line of A'], added: [], parentId: 'parentAA', from: 'parentAA', entry: null, board: null, boardLocked: false })
    const first = open()
    await ready()
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveValue('')
    first.unmount()
    stashDraft('abcd1234', { texts: ['blank draft'], added: [], parentId: null, from: null, entry: null, board: null, boardLocked: false })
    open('/make/abcd1234?from=gone0001', (r) => (r.path === '/api/v1/memes/gone0001' ? problem(404, 'not_found', 'x') : undefined))
    await ready()
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveValue('')
  })

  it('keeps another remix draft when the blank panel is edited', async () => {
    const kept = { texts: ['line of A'], added: [], parentId: 'parentAA', from: 'parentAA', entry: null, board: null, boardLocked: false }
    stashDraft('abcd1234', kept)
    open()
    await ready()
    await userEvent.type(screen.getByLabelText('Bubble 1', { selector: 'textarea' }), 'new')
    expect(peekDraft('abcd1234', 'parentAA', null)).toEqual(kept)
  })

  it('stores the remix with a signed-out draft so only that remix gets it back', async () => {
    auth = setAuth()
    const parent: MemeDetail = { ...saved, id: 'parentAA', mine: false }
    open('/make/abcd1234?from=parentAA', (r) => (r.path === '/api/v1/memes/parentAA' ? Response.json(parent) : undefined))
    await ready()
    await typeLine('mine')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    expect(auth.loginWithRedirect).toHaveBeenCalledWith({ appState: { returnTo: '/make/abcd1234?from=parentAA' } })
    expect(peekDraft('abcd1234', 'parentAA', null)).toMatchObject({ parentId: 'parentAA', from: 'parentAA', entry: null, board: null, boardLocked: false })
    expect(peekDraft('abcd1234', 'parentBB', null)).toBeNull()
    expect(peekDraft('abcd1234', null, null)).toBeNull()
  })

  it('fills a remix from the meme and saves it with its parent', async () => {
    const parent: MemeDetail = {
      ...saved,
      id: 'parent01',
      mine: false,
      content: {
        version: 2,
        areas: [{ area_id: 'a1', text: 'original line' }],
        added: [{ kind: 'box', style: 'blend', box: [0.1, 0.1, 0.4, 0.3], text: 'original added' }],
      },
    }
    open('/make/abcd1234?from=parent01', (r) => (r.path === '/api/v1/memes/parent01' ? Response.json(parent) : undefined))
    await ready()
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveValue('original line')
    expect(screen.getByLabelText('Added bubble 1', { selector: 'textarea' })).toHaveValue('original added')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    await screen.findByText(/^landed/)
    expect(posts[0]?.body).toMatchObject({ parent_id: 'parent01' })
  })

  it('starts from the new remix, not an earlier draft, when ?from changes on the same panel', async () => {
    const parent: MemeDetail = {
      ...saved,
      id: 'parent01',
      mine: false,
      content: { version: 2, areas: [{ area_id: 'a1', text: 'remix line' }], added: [] },
    }
    stashDraft('abcd1234', { texts: ['old draft'], added: [], parentId: null, from: null, entry: null, board: null, boardLocked: false })
    open('/make/abcd1234', (r) => (r.path === '/api/v1/memes/parent01' ? Response.json(parent) : undefined))
    await ready()
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveValue('old draft')
    // An edit spends the draft; a later remix link must not bring it back.
    await typeLine('!')
    await userEvent.click(screen.getByRole('link', { name: 'go remix' }))
    await waitFor(() => {
      expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveValue('remix line')
    })
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    await screen.findByText(/^landed/)
    expect(posts[0]?.body).toMatchObject({ parent_id: 'parent01', content: { areas: [{ text: 'remix line' }] } })
  })

  it('starts from the blank panel when the remixed meme is gone', async () => {
    open('/make/abcd1234?from=gone0001', (r) => (r.path === '/api/v1/memes/gone0001' ? problem(404, 'not_found', 'x') : undefined))
    await ready()
    expect(screen.getByText(/starts from the blank panel/)).toBeInTheDocument()
    expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveValue('')
  })

  it('drops the parent when the server refuses it', async () => {
    const parent: MemeDetail = { ...saved, id: 'parent01', mine: false }
    let first = true
    open('/make/abcd1234?from=parent01', (r) => {
      if (r.path === '/api/v1/memes/parent01') return Response.json(parent)
      if (r.method === 'POST' && first) {
        first = false
        return problem(422, 'bad_parent', 'x')
      }
      return undefined
    })
    await ready()
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('no longer available')
    await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
    await screen.findByText(/^landed/)
    expect(posts[1]?.body).not.toHaveProperty('parent_id')
  })

  describe('Save to', () => {
    const friday = boardOf({ id: 'brd00001', name: 'Friday strips' })
    const work = boardOf({ id: 'brd00002', name: 'Work', role: 'member' })
    const boardsAnswer = (r: Recorded): Response | undefined =>
      r.path === '/api/v1/me/boards' ? Response.json({ items: [friday, work], next_cursor: null }) : undefined
    const saveTo = () => screen.getByRole('combobox', { name: 'Save to' })

    it('offers Link and the boards the person is in, on Link by default', async () => {
      open('/make/abcd1234', boardsAnswer)
      await ready()
      await waitFor(() => {
        expect(saveTo()).toBeEnabled()
      })
      expect(Array.from(saveTo().querySelectorAll('option')).map((o) => o.textContent)).toEqual(['Link', 'Friday strips', 'Work'])
      expect(saveTo()).toHaveValue('')
      expect(screen.getByText('Anyone with the link can open it.')).toBeInTheDocument()
      await typeLine('hello')
      await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
      await screen.findByText(/^landed/)
      expect(posts[0]?.body).not.toHaveProperty('board_id')
    })

    it('starts on the board named by ?board= and saves there', async () => {
      open('/make/abcd1234?board=brd00001', boardsAnswer)
      await ready()
      await waitFor(() => {
        expect(saveTo()).toHaveValue('brd00001')
      })
      expect(screen.getByText('Only members of Friday strips can open it.')).toBeInTheDocument()
      await typeLine('hello')
      await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
      await screen.findByText(/^landed/)
      expect(posts[0]?.body).toMatchObject({ board_id: 'brd00001' })
    })

    it('makes a new idempotency key when Save to changes, and keeps it when it does not', async () => {
      open('/make/abcd1234?board=brd00001', (r) => boardsAnswer(r) ?? (r.method === 'POST' ? problem(429, 'save_in_flight', 'x') : undefined))
      await ready()
      await waitFor(() => {
        expect(saveTo()).toHaveValue('brd00001')
      })
      await typeLine('hello')
      const save = screen.getByRole('button', { name: 'Save and share' })
      await userEvent.click(save)
      await screen.findByRole('alert')
      await userEvent.click(save)
      await waitFor(() => {
        expect(posts).toHaveLength(2)
      })
      await userEvent.selectOptions(saveTo(), '')
      await userEvent.click(save)
      await waitFor(() => {
        expect(posts).toHaveLength(3)
      })
      const key = (i: number) => (posts[i]?.body as { idempotency_key: string }).idempotency_key
      expect(key(0)).toBe(key(1))
      expect(key(2)).not.toBe(key(0))
      expect(posts[2]?.body).not.toHaveProperty('board_id')
    })

    it('saves to a board picked from the list', async () => {
      open('/make/abcd1234', boardsAnswer)
      await ready()
      await waitFor(() => {
        expect(saveTo()).toBeEnabled()
      })
      await userEvent.selectOptions(saveTo(), 'Work')
      await typeLine('hello')
      await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
      await screen.findByText(/^landed/)
      expect(posts[0]?.body).toMatchObject({ board_id: 'brd00002' })
    })

    it('keeps a ?board= the person is not in, blocks Save with a message, and saves as a link only when Link is chosen', async () => {
      open('/make/abcd1234?board=other999', boardsAnswer)
      await ready()
      expect(await screen.findByText('You are not in that board. Choose Link or one of your boards.')).toBeInTheDocument()
      // The picker does not claim Link: it still shows the board that was asked for.
      expect(saveTo()).toHaveValue('other999')
      await typeLine('hello')
      const save = screen.getByRole('button', { name: 'Save and share' })
      expect(save).toBeDisabled()
      expect(posts).toHaveLength(0)
      await userEvent.selectOptions(saveTo(), '')
      expect(save).toBeEnabled()
      await userEvent.click(save)
      await screen.findByText(/^landed/)
      expect(posts[0]?.body).not.toHaveProperty('board_id')
    })

    it('blocks Save when the boards do not load, offers Try again, and never publishes as a link on its own', async () => {
      let up = false
      open('/make/abcd1234?board=brd00001', (r) => {
        if (r.path !== '/api/v1/me/boards') return undefined
        return up ? Response.json({ items: [friday, work], next_cursor: null }) : problem(500, 'internal', 'x')
      })
      await ready()
      expect(await screen.findByText('Could not load your boards. Try again, or choose Link.')).toBeInTheDocument()
      expect(saveTo()).toHaveValue('brd00001')
      await typeLine('hello')
      expect(screen.getByRole('button', { name: 'Save and share' })).toBeDisabled()
      expect(posts).toHaveLength(0)
      up = true
      await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'Save and share' })).toBeEnabled()
      })
      expect(saveTo()).toHaveValue('brd00001')
      await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
      await screen.findByText(/^landed/)
      expect(posts[0]?.body).toMatchObject({ board_id: 'brd00001' })
    })

    it('blocks a locked board remix whose board the person is no longer in', async () => {
      const parent = { ...saved, id: 'parent01', mine: false, board: { id: 'brd00009', name: 'Gone board' } } as MemeDetail
      open('/make/abcd1234?from=parent01', (r) => (r.path === '/api/v1/memes/parent01' ? Response.json(parent) : boardsAnswer(r)))
      await ready()
      expect(await screen.findByText(/You are no longer in/)).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Save and share' })).toBeDisabled()
    })

    it('does not block while signed out', async () => {
      auth = setAuth()
      open('/make/abcd1234?board=brd00001')
      await ready()
      await typeLine('hello')
      expect(screen.getByRole('button', { name: 'Save and share' })).toBeEnabled()
    })

    it('locks Save to for a remix of a board meme and saves to that board with its parent', async () => {
      const parent = { ...saved, id: 'parent01', mine: false, board: { id: 'brd00001', name: 'Friday strips' } } as MemeDetail
      open('/make/abcd1234?from=parent01&board=brd00002', (r) => {
        if (r.path === '/api/v1/memes/parent01') return Response.json(parent)
        return boardsAnswer(r)
      })
      await ready()
      await waitFor(() => {
        expect(saveTo()).toBeDisabled()
      })
      expect(saveTo()).toHaveValue('brd00001')
      expect(screen.getByText('This remixes a meme in Friday strips, so it saves there.')).toBeInTheDocument()
      await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
      await screen.findByText(/^landed/)
      expect(posts[0]?.body).toMatchObject({ board_id: 'brd00001', parent_id: 'parent01' })
    })

    it('lets a remix of a link meme go to a board', async () => {
      const parent = { ...saved, id: 'parent01', mine: false } as MemeDetail
      open('/make/abcd1234?from=parent01&board=brd00002', (r) => (r.path === '/api/v1/memes/parent01' ? Response.json(parent) : boardsAnswer(r)))
      await ready()
      await waitFor(() => {
        expect(saveTo()).toHaveValue('brd00002')
      })
      expect(saveTo()).toBeEnabled()
    })

    it('signed out: shows only Link, keeps the board in the draft, and restores it after sign-in', async () => {
      auth = setAuth()
      open('/make/abcd1234?board=brd00001')
      await ready()
      expect(Array.from(saveTo().querySelectorAll('option')).map((o) => o.textContent)).toEqual(['Link'])
      expect(screen.getByText('Sign in to save to a board. Until then this saves as a link.')).toBeInTheDocument()
      await typeLine('hello')
      await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
      expect(peekDraft('abcd1234', null, 'brd00001')).toMatchObject({ entry: 'brd00001', board: 'brd00001', boardLocked: false })
      expect(peekDraft('abcd1234', null, null)).toBeNull()
    })

    it('does not restore a plain Link draft over the board when the panel is opened from a board', async () => {
      stashDraft('abcd1234', { texts: ['old link draft'], added: [], parentId: null, from: null, entry: null, board: null, boardLocked: false })
      open('/make/abcd1234?board=brd00001', boardsAnswer)
      await ready()
      await waitFor(() => {
        expect(saveTo()).toHaveValue('brd00001')
      })
      expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveValue('')
      await typeLine('hello')
      await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
      await screen.findByText(/^landed/)
      expect(posts[0]?.body).toMatchObject({ board_id: 'brd00001' })
      // The plain draft is for the plain panel and is still there.
      expect(peekDraft('abcd1234', null, null)).not.toBeNull()
    })

    it('restores the destination chosen before sign-in for the same entry point, even when it is Link', async () => {
      stashDraft('abcd1234', { texts: ['kept'], added: [], parentId: null, from: null, entry: 'brd00001', board: null, boardLocked: false })
      open('/make/abcd1234?board=brd00001', boardsAnswer)
      await ready()
      await waitFor(() => {
        expect(saveTo()).toBeEnabled()
      })
      expect(screen.getByLabelText('Bubble 1', { selector: 'textarea' })).toHaveValue('kept')
      expect(saveTo()).toHaveValue('')
    })

    it("restores a draft's board and its lock", async () => {
      stashDraft('abcd1234', { texts: ['kept'], added: [], parentId: 'parent01', from: null, entry: null, board: 'brd00001', boardLocked: true })
      open('/make/abcd1234', boardsAnswer)
      await ready()
      await waitFor(() => {
        expect(saveTo()).toBeDisabled()
      })
      expect(saveTo()).toHaveValue('brd00001')
      await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
      await screen.findByText(/^landed/)
      expect(posts[0]?.body).toMatchObject({ board_id: 'brd00001', parent_id: 'parent01' })
    })

    it('keeps the board when the server says it is no longer open, and asks for the boards again', async () => {
      let lists = 0
      open('/make/abcd1234?board=brd00001', (r) => {
        if (r.path === '/api/v1/me/boards') {
          lists += 1
          return Response.json({ items: [friday, work], next_cursor: null })
        }
        return r.method === 'POST' ? problem(422, 'bad_board', 'x') : undefined
      })
      await ready()
      await waitFor(() => {
        expect(saveTo()).toHaveValue('brd00001')
      })
      await typeLine('hello')
      await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('You can no longer save to that board')
      // It does not slip to Link; the list is fetched again so the picker can say why.
      await waitFor(() => {
        expect(lists).toBe(2)
      })
      await waitFor(() => {
        expect(saveTo()).toHaveValue('brd00001')
      })
    })

    it('locks Save to while a save runs', async () => {
      let release: () => void = () => undefined
      gate = new Promise<void>((resolve) => {
        release = resolve
      })
      open('/make/abcd1234', boardsAnswer)
      await ready()
      await waitFor(() => {
        expect(saveTo()).toBeEnabled()
      })
      await typeLine('hello')
      await userEvent.click(screen.getByRole('button', { name: 'Save and share' }))
      expect(saveTo()).toBeDisabled()
      release()
      await screen.findByText(/^landed/)
    })
  })
})
