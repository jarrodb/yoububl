import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Invites } from './Invites'

vi.mock('@auth0/auth0-react', () => import('../../test/auth0'))

describe('Invites', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('keeps a link made while the first list is loading when that list lands late', async () => {
    let answerList: ((r: Response) => void) | null = null
    vi.stubGlobal(
      'fetch',
      vi.fn((input: Request) => {
        const path = new URL(input.url).pathname
        if (input.method === 'GET' && path === '/api/v1/boards/brd00001/invites') {
          return new Promise<Response>((resolve) => {
            answerList = resolve
          })
        }
        if (input.method === 'POST' && path === '/api/v1/boards/brd00001/invites') {
          return Promise.resolve(
            Response.json({ id: 'invNEW01', token: 'tok', url: 'https://yoububl.test/join/tok', expires_at: '2026-12-18T10:00:00Z' }, { status: 201 }),
          )
        }
        return Promise.resolve(Response.json({}))
      }),
    )
    const user = userEvent.setup()
    render(<Invites boardId="brd00001" />)
    await waitFor(() => {
      expect(answerList).not.toBeNull()
    })
    await user.click(screen.getByRole('button', { name: 'Create link' }))
    await screen.findByLabelText('New invite link')
    // The list was read before the new link existed and answers after it.
    await act(async () => {
      answerList?.(Response.json({ items: [{ id: 'invOLD01', created_at: '2026-12-10T10:00:00Z', expires_at: '2026-12-11T10:00:00Z' }] }))
      await Promise.resolve()
    })
    await user.click(screen.getByRole('button', { name: 'Done' }))
    const list = await screen.findByRole('list', { name: 'Open invite links' })
    await waitFor(() => {
      expect(within(list).getAllByRole('button', { name: /^Revoke/ })).toHaveLength(2)
    })
  })
})
