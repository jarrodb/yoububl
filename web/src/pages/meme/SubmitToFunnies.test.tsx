import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { MemeSubmission } from '../../api/funnies'
import { problem, stubApi } from '../../test/api'
import type { Recorded } from '../../test/api'
import { SubmitToFunnies } from './SubmitToFunnies'

let calls: Recorded[]

function open(answer: (r: Recorded) => Response | undefined, props: { featured?: boolean; submission?: MemeSubmission | null } = {}) {
  calls = []
  stubApi((r) => {
    calls.push(r)
    return r.path === '/api/v1/memes/meme0001/submission' ? answer(r) : undefined
  })
  const onStale = vi.fn()
  render(<SubmitToFunnies id="meme0001" featured={props.featured ?? false} submission={props.submission ?? null} onStale={onStale} />)
  return { onStale }
}

const pending: MemeSubmission = { status: 'pending', reason: null, created_at: '2026-12-11T10:00:00Z' }
const created = () => Response.json(pending, { status: 201 })

describe('SubmitToFunnies', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('asks in place first: what happens, and the limits, with Cancel focused and nothing sent', async () => {
    open(created)
    await userEvent.click(screen.getByRole('button', { name: 'Submit to Funnies' }))
    expect(screen.getByText(/A moderator reviews every submission and may decline it\. You can submit 3 memes a day, and each meme once\./)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(calls).toHaveLength(0)
  })

  it('goes back to the button on Cancel, with focus on it', async () => {
    open(created)
    await userEvent.click(screen.getByRole('button', { name: 'Submit to Funnies' }))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.getByRole('button', { name: 'Submit to Funnies' })).toHaveFocus()
    expect(calls).toHaveLength(0)
  })

  it('submits with POST and no body, then says it is in review and moves focus there', async () => {
    open(created)
    await userEvent.click(screen.getByRole('button', { name: 'Submit to Funnies' }))
    await userEvent.click(screen.getByRole('button', { name: 'Submit meme' }))
    const line = await screen.findByText('In review for Funnies')
    expect(line).toHaveFocus()
    expect(screen.queryByRole('button', { name: 'Submit to Funnies' })).not.toBeInTheDocument()
    expect(calls[0]).toMatchObject({ method: 'POST', body: null })
  })

  it.each([
    [{ status: 'pending', reason: null, created_at: 'x' }, 'In review for Funnies'],
    [{ status: 'approved', reason: null, created_at: 'x' }, 'In Funnies'],
    [{ status: 'rejected', reason: 'Too close to a repost.', created_at: 'x' }, 'Not accepted for Funnies: Too close to a repost.'],
    [{ status: 'rejected', reason: null, created_at: 'x' }, 'Not accepted for Funnies'],
  ] satisfies [MemeSubmission, string][])('shows a stored %j submission as "%s", with no way to submit again', (submission, words) => {
    open(() => undefined, { submission })
    expect(screen.getByText(words)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Submit/ })).not.toBeInTheDocument()
  })

  it('says In Funnies for a meme that is featured, whatever its submission', () => {
    open(() => undefined, { featured: true })
    expect(screen.getByText('In Funnies')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Submit/ })).not.toBeInTheDocument()
  })

  it.each([
    [403, 'suspended', 'Your account is suspended, so you cannot submit.'],
    [403, 'account_too_new', 'Accounts can submit to Funnies after they are 24 hours old.'],
    [403, 'not_author', 'Only the person who made a meme can submit it.'],
    [404, 'not_found', 'This meme is no longer available.'],
    [409, 'already_featured', 'This meme is already in Funnies.'],
    [409, 'already_submitted', 'This meme was already submitted.'],
    [409, 'rejected', 'This meme was not accepted, and a meme can be submitted once.'],
    [422, 'board_meme', 'A meme saved to a board cannot go to Funnies.'],
    [422, 'not_published', 'Only a published meme can be submitted.'],
    [429, 'submit_limit', 'You have submitted 3 memes today. Try again tomorrow.'],
    [401, 'unauthorized', 'Your session ended. Sign in again, then submit.'],
  ])('shows the reason for a %i %s refusal and keeps the question open', async (status, code, words) => {
    open(() => problem(status, code, 'raw detail'))
    await userEvent.click(screen.getByRole('button', { name: 'Submit to Funnies' }))
    await userEvent.click(screen.getByRole('button', { name: 'Submit meme' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(words)
    expect(screen.getByRole('button', { name: 'Submit meme' })).toBeEnabled()
  })

  it("shows the server's own sentence for a filtered caption", async () => {
    open(() => problem(422, 'filtered', 'Funnies does not take that wording. Change it and save a new meme.'))
    await userEvent.click(screen.getByRole('button', { name: 'Submit to Funnies' }))
    await userEvent.click(screen.getByRole('button', { name: 'Submit meme' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Funnies does not take that wording. Change it and save a new meme.')
  })

  it('has its own sentence for a filtered caption when the server sends none', async () => {
    open(() => Response.json({ status: 422, code: 'filtered' }, { status: 422, headers: { 'Content-Type': 'application/problem+json' } }))
    await userEvent.click(screen.getByRole('button', { name: 'Submit to Funnies' }))
    await userEvent.click(screen.getByRole('button', { name: 'Submit meme' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Funnies does not take that wording. Change it and save a new meme.')
  })

  it.each(['already_featured', 'already_submitted', 'rejected'])('asks the page to fetch the meme again after %s, since the page was out of date', async (code) => {
    const { onStale } = open(() => problem(409, code, 'x'))
    await userEvent.click(screen.getByRole('button', { name: 'Submit to Funnies' }))
    await userEvent.click(screen.getByRole('button', { name: 'Submit meme' }))
    await waitFor(() => {
      expect(onStale).toHaveBeenCalledTimes(1)
    })
  })

  it('does not ask the page to refetch for other refusals', async () => {
    const { onStale } = open(() => problem(429, 'submit_limit', 'x'))
    await userEvent.click(screen.getByRole('button', { name: 'Submit to Funnies' }))
    await userEvent.click(screen.getByRole('button', { name: 'Submit meme' }))
    await screen.findByRole('alert')
    expect(onStale).not.toHaveBeenCalled()
  })
})
