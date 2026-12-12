import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { problem } from '../test/api'
import { setAuth } from '../test/auth0'
import type { FakeAuth } from '../test/auth0'
import { LikeButton } from './LikeButton'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

interface Call {
  method: string
  path: string
}

let calls: Call[]
let auth: FakeAuth
let release: ((r: Response) => void) | null

/** Answers likes by hand: a response, or a hold the test lets go of. */
function server(answer: (c: Call) => Response | 'hold') {
  calls = []
  release = null
  vi.stubGlobal(
    'fetch',
    vi.fn((input: Request) => {
      const c = { method: input.method, path: new URL(input.url).pathname }
      calls.push(c)
      const out = answer(c)
      if (out !== 'hold') return Promise.resolve(out)
      return new Promise<Response>((resolve) => {
        release = resolve
      })
    }),
  )
}

const state = (likes: number, liked: boolean) => Response.json({ likes, liked })

function open(props: { likes?: number; liked?: boolean; own?: boolean } = {}) {
  return render(
    <MemoryRouter>
      <LikeButton id="meme0001" likes={props.likes ?? 3} liked={props.liked ?? false} own={props.own} />
    </MemoryRouter>,
  )
}

describe('LikeButton', () => {
  beforeEach(() => {
    auth = setAuth({ isAuthenticated: true })
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('likes: the heart is pressed and counted at once, and settles on the server number', async () => {
    server(() => 'hold')
    open()
    const button = screen.getByRole('button', { name: 'Like, 3 likes' })
    expect(button).toHaveAttribute('aria-pressed', 'false')
    await userEvent.click(button)
    // Before the server answers.
    expect(screen.getByRole('button', { name: 'Like, 4 likes' })).toHaveAttribute('aria-pressed', 'true')
    release?.(state(5, true))
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Like, 5 likes' })).toHaveAttribute('aria-pressed', 'true')
    })
    expect(calls).toEqual([{ method: 'PUT', path: '/api/v1/memes/meme0001/like' }])
  })

  it('unlikes with DELETE and counts down', async () => {
    server(() => state(2, false))
    open({ likes: 3, liked: true })
    await userEvent.click(screen.getByRole('button', { name: 'Like, 3 likes' }))
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Like, 2 likes' })).toHaveAttribute('aria-pressed', 'false')
    })
    expect(calls).toEqual([{ method: 'DELETE', path: '/api/v1/memes/meme0001/like' }])
  })

  it('never shows a negative count while it waits', async () => {
    server(() => 'hold')
    open({ likes: 0, liked: true })
    await userEvent.click(screen.getByRole('button', { name: 'Like, 0 likes' }))
    expect(screen.getByRole('button', { name: 'Like, 0 likes' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('ignores presses while one is in flight', async () => {
    server(() => 'hold')
    open()
    const button = screen.getByRole('button', { name: 'Like, 3 likes' })
    await userEvent.click(button)
    await userEvent.click(screen.getByRole('button', { name: 'Like, 4 likes' }))
    expect(calls).toHaveLength(1)
    release?.(state(4, true))
  })

  it.each([
    [403, 'own_meme', 'You cannot like your own meme.'],
    [429, 'like_limit', 'You have liked as many memes as one day allows. Try again tomorrow.'],
    [403, 'suspended', 'Your account is suspended, so you can only remove likes.'],
    [404, 'not_found', 'This meme is not in Funnies.'],
    [401, 'unauthorized', 'Your session ended. Sign in again, then like.'],
  ])('goes back and says why when the server refuses with %i %s', async (status, code, words) => {
    server(() => problem(status, code, 'raw'))
    open()
    await userEvent.click(screen.getByRole('button', { name: 'Like, 3 likes' }))
    await waitFor(() => {
      expect(screen.getByRole('status')).toHaveTextContent(words)
    })
    expect(screen.getByRole('button', { name: 'Like, 3 likes' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('goes back when the server cannot be reached, and clears the reason on the next try', async () => {
    let up = false
    server(() => (up ? state(4, true) : problem(500, 'internal', 'x')))
    open()
    await userEvent.click(screen.getByRole('button', { name: 'Like, 3 likes' }))
    await waitFor(() => {
      expect(screen.getByRole('status')).not.toBeEmptyDOMElement()
    })
    up = true
    await userEvent.click(screen.getByRole('button', { name: 'Like, 3 likes' }))
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Like, 4 likes' })).toHaveAttribute('aria-pressed', 'true')
    })
    expect(screen.getByRole('status')).toBeEmptyDOMElement()
  })

  it('signed out: opens sign-in and sends nothing', async () => {
    auth = setAuth()
    server(() => state(4, true))
    open()
    await userEvent.click(screen.getByRole('button', { name: 'Like, 3 likes' }))
    expect(auth.loginWithRedirect).toHaveBeenCalledTimes(1)
    expect(calls).toHaveLength(0)
    expect(screen.getByRole('button', { name: 'Like, 3 likes' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('on one\'s own meme: the count only, no button', () => {
    server(() => state(1, false))
    open({ likes: 7, own: true })
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    expect(screen.getByRole('img', { name: '7 likes' })).toBeInTheDocument()
  })

  it('says 1 like in the singular', () => {
    server(() => state(1, false))
    open({ likes: 1, own: true })
    expect(screen.getByRole('img', { name: '1 like' })).toBeInTheDocument()
  })
})
