import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { MemeDetail } from '../../api/saved'
import { problem, stubApi } from '../../test/api'
import type { Recorded } from '../../test/api'
import { ModerationNotice, SUPERSEDED } from './ModerationNotice'

type Moderation = NonNullable<MemeDetail['moderation']>

const moderation = (over: Partial<Moderation> = {}): Moderation => ({
  action: 'hide',
  action_id: 'act00001',
  reason: 'Not suitable.',
  at: '2026-12-10T09:00:00Z',
  appeal: null,
  can_appeal: true,
  ...over,
})

let calls: Recorded[]

function open(m: Moderation, answer: (r: Recorded) => Response | undefined = () => undefined) {
  calls = []
  stubApi((r) => {
    calls.push(r)
    return r.path === '/api/v1/memes/meme0001/appeal' ? answer(r) : undefined
  })
  const onStale = vi.fn()
  render(<ModerationNotice memeId="meme0001" moderation={m} onStale={onStale} />)
  return { onStale }
}

const created = () => Response.json({ status: 'pending', decision_reason: null, created_at: '2026-12-10T10:00:00Z' }, { status: 201 })

describe('ModerationNotice', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it.each([
    [moderation(), 'Hidden by a moderator. Not suitable.'],
    [moderation({ action: 'remove', reason: 'Breaks the rules.' }), 'Removed by a moderator. Breaks the rules.'],
    [moderation({ action: 'hide', reason: null }), 'Hidden by a moderator.'],
    [moderation({ action: 'auto_hide', reason: 'Hidden after reports while a moderator looks at it.' }), 'Hidden after reports while a moderator looks at it.'],
  ])('says what was done and why: %#', (m, words) => {
    open(m)
    expect(screen.getByText(words)).toBeInTheDocument()
  })

  it('opens the appeal form in place, focused, with the once-only limit named', async () => {
    open(moderation())
    await userEvent.click(screen.getByRole('button', { name: 'Appeal' }))
    expect(screen.getByLabelText('Note for the moderator')).toHaveFocus()
    expect(screen.getByText(/You can appeal once\./)).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.getByRole('button', { name: 'Appeal' })).toHaveFocus()
  })

  it('asks for a note before sending', async () => {
    open(moderation())
    await userEvent.click(screen.getByRole('button', { name: 'Appeal' }))
    await userEvent.click(screen.getByRole('button', { name: 'Send appeal' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Write a note for the moderator.')
    expect(calls).toHaveLength(0)
  })

  it('sends the trimmed note, then shows the appeal as pending and offers it no more', async () => {
    open(moderation(), created)
    await userEvent.click(screen.getByRole('button', { name: 'Appeal' }))
    await userEvent.type(screen.getByLabelText('Note for the moderator'), '  It was a joke about my cat.  ')
    await userEvent.click(screen.getByRole('button', { name: 'Send appeal' }))
    const line = await screen.findByText(/^Appeal sent .* A moderator will decide\.$/)
    expect(line).toHaveFocus()
    expect(screen.queryByRole('button', { name: 'Appeal' })).not.toBeInTheDocument()
    expect(calls[0]).toMatchObject({ method: 'POST', body: { action_id: 'act00001', note: 'It was a joke about my cat.' } })
  })

  it.each([
    [moderation({ can_appeal: false, appeal: { status: 'pending', decision_reason: null, created_at: '2026-12-10T10:00:00Z' } }), /^Appeal sent .* A moderator will decide\.$/],
    [moderation({ can_appeal: false, appeal: { status: 'upheld', decision_reason: 'The rules are clear.', created_at: 'x' } }), 'Appeal decided: the decision stands. The rules are clear.'],
    [moderation({ can_appeal: false, appeal: { status: 'upheld', decision_reason: null, created_at: 'x' } }), 'Appeal decided: the decision stands.'],
    [moderation({ can_appeal: false, appeal: { status: 'reversed', decision_reason: 'Fair enough.', created_at: 'x' } }), 'Appeal accepted. Fair enough.'],
  ])('shows an appeal already made: %#', (m, words) => {
    open(m)
    expect(screen.getByText(words)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Appeal' })).not.toBeInTheDocument()
  })

  it('offers no appeal when it cannot be made', () => {
    open(moderation({ can_appeal: false }))
    expect(screen.queryByRole('button', { name: 'Appeal' })).not.toBeInTheDocument()
  })

  it.each([
    [422, 'bad_note', 'Write a note of 1 to 500 characters.'],
    [409, 'already_appealed', 'This was already appealed.'],
    [422, 'not_appealable', 'This can no longer be appealed.'],
    [404, 'not_found', 'This meme is no longer available.'],
    [401, 'unauthorized', 'Your session ended. Sign in again, then appeal.'],
  ])('shows the reason for a %i %s refusal and keeps the note', async (status, code, words) => {
    const { onStale } = open(moderation(), () => problem(status, code, 'raw'))
    await userEvent.click(screen.getByRole('button', { name: 'Appeal' }))
    await userEvent.type(screen.getByLabelText('Note for the moderator'), 'My note')
    await userEvent.click(screen.getByRole('button', { name: 'Send appeal' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(words)
    expect(screen.getByLabelText('Note for the moderator')).toHaveValue('My note')
    // A page that was out of date about the appeal fetches the meme again.
    if (code === 'already_appealed' || code === 'not_appealable') await waitFor(() => { expect(onStale).toHaveBeenCalledTimes(1) })
    else expect(onStale).not.toHaveBeenCalled()
  })

  it('sends the ID of the action the author was shown', async () => {
    open(moderation({ action_id: 'act00042' }), created)
    await userEvent.click(screen.getByRole('button', { name: 'Appeal' }))
    await userEvent.type(screen.getByLabelText('Note for the moderator'), 'Please look again.')
    await userEvent.click(screen.getByRole('button', { name: 'Send appeal' }))
    await screen.findByText(/A moderator will decide\./)
    expect(calls[0]?.body).toEqual({ action_id: 'act00042', note: 'Please look again.' })
  })

  it('on a superseded decision files nothing, closes the form, and asks the page to fetch the meme with the reason why', async () => {
    const { onStale } = open(moderation(), () =>
      Response.json({ status: 409, code: 'stale', state: 'superseded' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } }),
    )
    await userEvent.click(screen.getByRole('button', { name: 'Appeal' }))
    await userEvent.type(screen.getByLabelText('Note for the moderator'), 'My note')
    await userEvent.click(screen.getByRole('button', { name: 'Send appeal' }))
    await waitFor(() => {
      expect(onStale).toHaveBeenCalledWith(SUPERSEDED)
    })
    expect(screen.queryByRole('form', { name: 'Appeal' })).not.toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    // The appeal is offered again, for the decision the page shows now.
    expect(screen.getByRole('button', { name: 'Appeal' })).toBeInTheDocument()
  })

  it('shows what the page says about a changed decision, while the appeal can still be made', () => {
    calls = []
    stubApi(() => undefined)
    render(<ModerationNotice memeId="meme0001" moderation={moderation()} onStale={vi.fn()} notice="The decision changed." />)
    expect(screen.getByText('The decision changed.')).toBeInTheDocument()
  })

  it('limits the note to 500 characters and counts them', async () => {
    open(moderation())
    await userEvent.click(screen.getByRole('button', { name: 'Appeal' }))
    const field = screen.getByLabelText('Note for the moderator')
    expect(field).toHaveAttribute('maxlength', '500')
    await userEvent.type(field, 'abc')
    expect(screen.getByText(/3 of 500/)).toBeInTheDocument()
  })
})
