import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { problem, stubApi } from '../../test/api'
import type { Recorded } from '../../test/api'
import { ReportForm } from './ReportForm'

function open(answer: () => Response = () => new Response(null, { status: 204 })) {
  const sent: Recorded[] = []
  stubApi((r) => {
    if (r.path !== '/api/v1/memes/meme0001/reports') return undefined
    sent.push(r)
    return answer()
  })
  const onClose = vi.fn()
  render(<ReportForm id="meme0001" onClose={onClose} />)
  return { sent, onClose }
}

describe('ReportForm', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('opens on the first reason with every reason as a radio', () => {
    open()
    const radios = screen.getAllByRole('radio').map((r) => r.closest('label')?.textContent)
    expect(radios).toEqual(['Hateful', 'Sexual', 'Harassment', 'Spam', 'Other'])
    expect(screen.getByRole('radio', { name: 'Hateful' })).toHaveFocus()
  })

  it('asks for a reason before sending anything', async () => {
    const { sent } = open()
    await userEvent.click(screen.getByRole('button', { name: 'Send report' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Choose a reason.')
    expect(sent).toHaveLength(0)
  })

  it('sends the reason alone, then thanks the reporter', async () => {
    const { sent } = open()
    await userEvent.click(screen.getByRole('radio', { name: 'Spam' }))
    await userEvent.click(screen.getByRole('button', { name: 'Send report' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Report sent.')
    expect(sent[0]?.body).toEqual({ reason: 'spam' })
    expect(screen.getByRole('button', { name: 'Done' })).toHaveFocus()
  })

  it('sends a trimmed note when there is one', async () => {
    const { sent } = open()
    await userEvent.click(screen.getByRole('radio', { name: 'Harassment' }))
    await userEvent.type(screen.getByLabelText('Note (optional)'), '  names a person  ')
    await userEvent.click(screen.getByRole('button', { name: 'Send report' }))
    await screen.findByRole('status')
    expect(sent[0]?.body).toEqual({ reason: 'harassment', note: 'names a person' })
  })

  it('requires a note for Other and says so by the field', async () => {
    const { sent } = open()
    await userEvent.click(screen.getByRole('radio', { name: 'Other' }))
    expect(screen.getByLabelText('Note')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Send report' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Add a note when the reason is Other.')
    expect(screen.getByLabelText('Note')).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText('Note')).toHaveFocus()
    expect(sent).toHaveLength(0)
  })

  it('limits the note to 500 characters and counts them', async () => {
    open()
    const note = screen.getByLabelText('Note (optional)')
    expect(note).toHaveAttribute('maxlength', '500')
    await userEvent.type(note, 'abc')
    expect(screen.getByText('3 of 500')).toBeInTheDocument()
  })

  it.each([
    [403, 'account_too_new', 'Accounts can report memes after they are 24 hours old.'],
    [409, 'already_reported', 'You already reported this meme.'],
    [422, 'own_meme', 'You cannot report your own meme.'],
    [422, 'note_required', 'Add a note when the reason is Other.'],
    [404, 'not_found', 'This meme is no longer available.'],
    [401, 'unauthorized', 'Your session ended. Sign in again, then report.'],
  ])('says in plain words why a %i %s refusal happened', async (status, code, words) => {
    open(() => problem(status, code, 'raw detail'))
    await userEvent.click(screen.getByRole('radio', { name: 'Spam' }))
    await userEvent.click(screen.getByRole('button', { name: 'Send report' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(words)
    // The form stays, so the reporter can read it and cancel.
    expect(screen.getByRole('button', { name: 'Send report' })).toBeEnabled()
  })

  it('says so when the server cannot be reached', async () => {
    stubApi()
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('network')))
    render(<ReportForm id="meme0001" onClose={() => undefined} />)
    await userEvent.click(screen.getByRole('radio', { name: 'Spam' }))
    await userEvent.click(screen.getByRole('button', { name: 'Send report' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Check your connection.')
  })

  it('closes on Cancel and on Done', async () => {
    const { onClose } = open()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onClose).toHaveBeenCalledTimes(1)
    await userEvent.click(screen.getByRole('radio', { name: 'Spam' }))
    await userEvent.click(screen.getByRole('button', { name: 'Send report' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Done' }))
    await waitFor(() => {
      expect(onClose).toHaveBeenCalledTimes(2)
    })
  })
})
