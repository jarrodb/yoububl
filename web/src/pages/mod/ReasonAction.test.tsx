import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { ApiProblem, Outcome } from '../../api/saved'
import { ReasonAction } from './ReasonAction'
import { checkReason } from './reason'

const ok: Outcome<void> = { ok: true, data: undefined, created: false }
const refused = (status: number, code: string | null, extra: Partial<ApiProblem> = {}): Outcome<void> => ({
  ok: false,
  problem: { status, code, detail: null, area: null, retryAfter: null, state: null, ...extra },
})

function open(over: Partial<Parameters<typeof ReasonAction>[0]> = {}) {
  const run = vi.fn<(reason: string) => Promise<Outcome<unknown>>>(() => Promise.resolve(ok))
  const onDone = vi.fn()
  const onStale = vi.fn()
  render(
    <ReasonAction
      label="Hide"
      confirmLabel="Hide meme"
      busyLabel="Hiding"
      reason
      run={run}
      onDone={onDone}
      onStale={onStale}
      {...over}
    />,
  )
  return { run, onDone, onStale }
}

describe('checkReason', () => {
  it.each([
    ['', true, 'Give a reason.'],
    ['   ', true, 'Give a reason.'],
    ['', false, null],
    ['fine', true, null],
    ['x'.repeat(300), true, null],
    ['x'.repeat(301), true, 'Use at most 300 characters.'],
    ['line one\nline two', true, null],
    ['bad \u0007 bell', true, 'Use letters, numbers and punctuation only.'],
  ])('%j (required %s) gives %j', (text, required, want) => {
    expect(checkReason(text, required)).toBe(want)
  })
})

describe('ReasonAction', () => {
  it('opens a labelled field in place, focused, and cancels back to the button with focus on it', async () => {
    open()
    await userEvent.click(screen.getByRole('button', { name: 'Hide' }))
    expect(screen.getByLabelText('Reason')).toHaveFocus()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.getByRole('button', { name: 'Hide' })).toHaveFocus()
  })

  it('will not send without a reason when one is required, and says so by the field', async () => {
    const { run } = open()
    await userEvent.click(screen.getByRole('button', { name: 'Hide' }))
    await userEvent.click(screen.getByRole('button', { name: 'Hide meme' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Give a reason.')
    expect(screen.getByLabelText('Reason')).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText('Reason')).toHaveFocus()
    expect(run).not.toHaveBeenCalled()
  })

  it('sends the trimmed reason and reports done', async () => {
    const { run, onDone } = open()
    await userEvent.click(screen.getByRole('button', { name: 'Hide' }))
    await userEvent.type(screen.getByLabelText('Reason'), '  against the rules  ')
    await userEvent.click(screen.getByRole('button', { name: 'Hide meme' }))
    await waitFor(() => {
      expect(onDone).toHaveBeenCalledTimes(1)
    })
    expect(run).toHaveBeenCalledWith('against the rules')
  })

  it('starts over after it went through, so an item that stays or comes back has its button and an empty field', async () => {
    const { onDone } = open()
    await userEvent.click(screen.getByRole('button', { name: 'Hide' }))
    await userEvent.type(screen.getByLabelText('Reason'), 'against the rules')
    await userEvent.click(screen.getByRole('button', { name: 'Hide meme' }))
    await waitFor(() => {
      expect(onDone).toHaveBeenCalledTimes(1)
    })
    expect(screen.queryByLabelText('Reason')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Hide' }))
    expect(screen.getByLabelText('Reason')).toHaveValue('')
  })

  it('sends with no reason when it is optional', async () => {
    const { run, onDone } = open({ reason: false })
    await userEvent.click(screen.getByRole('button', { name: 'Hide' }))
    expect(screen.getByLabelText('Reason (optional)')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Hide meme' }))
    await waitFor(() => {
      expect(onDone).toHaveBeenCalled()
    })
    expect(run).toHaveBeenCalledWith('')
  })

  it('acts at once, with no field, when no reason is asked', async () => {
    const { run, onDone } = open({ reason: 'none', label: 'Approve' })
    await userEvent.click(screen.getByRole('button', { name: 'Approve' }))
    await waitFor(() => {
      expect(onDone).toHaveBeenCalled()
    })
    expect(run).toHaveBeenCalledWith('')
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
  })

  it('hands a 409 stale to onStale and shows no error of its own', async () => {
    const { onStale, onDone } = open({ run: () => Promise.resolve(refused(409, 'stale', { state: 'hidden' })) })
    await userEvent.click(screen.getByRole('button', { name: 'Hide' }))
    await userEvent.type(screen.getByLabelText('Reason'), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Hide meme' }))
    await waitFor(() => {
      expect(onStale).toHaveBeenCalledTimes(1)
    })
    expect(onStale.mock.calls[0]?.[0]).toMatchObject({ code: 'stale', state: 'hidden' })
    expect(onDone).not.toHaveBeenCalled()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('shows other refusals in words and keeps the field', async () => {
    open({
      run: () => Promise.resolve(refused(403, 'protected_user')),
      failure: (p) => (p.code === 'protected_user' ? 'Moderators and admins cannot be suspended.' : null),
    })
    await userEvent.click(screen.getByRole('button', { name: 'Hide' }))
    await userEvent.type(screen.getByLabelText('Reason'), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Hide meme' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Moderators and admins cannot be suspended.')
    expect(screen.getByLabelText('Reason')).toHaveValue('x')
    expect(screen.getByRole('button', { name: 'Hide meme' })).toBeEnabled()
  })

  it('falls back to the server detail, then to a plain sentence', async () => {
    open({ run: () => Promise.resolve(refused(500, 'internal', { detail: 'The server broke.' })) })
    await userEvent.click(screen.getByRole('button', { name: 'Hide' }))
    await userEvent.type(screen.getByLabelText('Reason'), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Hide meme' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('The server broke.')
  })

  it('shows a refusal of an at-once action beside the button', async () => {
    open({ reason: 'none', label: 'Approve', run: () => Promise.resolve(refused(0, null)) })
    await userEvent.click(screen.getByRole('button', { name: 'Approve' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Check your connection.')
  })
})
