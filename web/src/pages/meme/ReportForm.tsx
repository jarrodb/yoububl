import { useEffect, useId, useRef, useState } from 'react'
import type { SubmitEvent } from 'react'
import { REPORT_REASONS, reportOne } from '../../api/saved'
import type { ReportReason } from '../../api/saved'
import { reportRefusal } from './reportRefusal'

const REASONS: Record<ReportReason, string> = {
  hateful: 'Hateful',
  sexual: 'Sexual',
  harassment: 'Harassment',
  spam: 'Spam',
  other: 'Other',
}

const NOTE_MAX = 500

interface ReportFormProps {
  id: string
  onClose: () => void
}

/** Reason, optional note, send. Shown in place of the Report button. */
export function ReportForm({ id, onClose }: ReportFormProps) {
  const [reason, setReason] = useState<ReportReason | null>(null)
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [touched, setTouched] = useState(false)
  const alive = useRef(true)
  const firstRadio = useRef<HTMLInputElement>(null)
  const noteField = useRef<HTMLTextAreaElement>(null)
  const closeButton = useRef<HTMLButtonElement>(null)
  const ids = useId()
  const noteId = `${ids}-note`
  const noteHelp = `${ids}-help`

  useEffect(() => {
    alive.current = true
    firstRadio.current?.focus()
    return () => {
      alive.current = false
    }
  }, [])

  const trimmed = note.trim()
  const missingNote = reason === 'other' && trimmed === ''
  const noteError = touched && missingNote ? 'Add a note when the reason is Other.' : null

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    if (busy) return
    setTouched(true)
    if (reason === null) {
      setError('Choose a reason.')
      firstRadio.current?.focus()
      return
    }
    if (missingNote) {
      noteField.current?.focus()
      return
    }
    setBusy(true)
    setError(null)
    const out = await reportOne(id, { reason, ...(trimmed === '' ? {} : { note: trimmed }) })
    if (!alive.current) return
    setBusy(false)
    if (out.ok) {
      setSent(true)
      return
    }
    setError(reportRefusal(out.problem))
  }

  // The form is replaced by the confirmation; keep focus on something that exists.
  useEffect(() => {
    if (sent) closeButton.current?.focus()
  }, [sent])

  if (sent) {
    return (
      <div className="confirm">
        <p role="status">Report sent. A moderator will look at this meme.</p>
        <div className="form-actions">
          <button ref={closeButton} type="button" className="button" onClick={onClose}>
            Done
          </button>
        </div>
      </div>
    )
  }

  return (
    <form className="form report" onSubmit={(e) => void submit(e)} noValidate aria-label="Report this meme">
      <fieldset className="choices">
        <legend>Why are you reporting this meme?</legend>
        {REPORT_REASONS.map((r, i) => (
          <label key={r} className="choice">
            <input
              ref={i === 0 ? firstRadio : undefined}
              type="radio"
              name="reason"
              value={r}
              checked={reason === r}
              onChange={() => {
                setReason(r)
                setError(null)
              }}
            />
            <span>{REASONS[r]}</span>
          </label>
        ))}
      </fieldset>
      <div className="field">
        <label htmlFor={noteId}>{reason === 'other' ? 'Note' : 'Note (optional)'}</label>
        <textarea
          ref={noteField}
          id={noteId}
          className="text-input"
          rows={3}
          maxLength={NOTE_MAX}
          value={note}
          aria-invalid={noteError ? true : undefined}
          aria-describedby={noteHelp}
          onChange={(e) => {
            setNote(e.target.value)
            setError(null)
          }}
        />
        <p id={noteHelp} className={noteError ? 'form-error' : 'field-note'} role={noteError ? 'alert' : undefined}>
          {noteError ?? `${String(note.length)} of ${String(NOTE_MAX)}`}
        </p>
      </div>
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <div className="form-actions">
        <button type="submit" className="button button-primary" disabled={busy}>
          {busy ? 'Sending' : 'Send report'}
        </button>
        <button type="button" className="button" onClick={onClose} disabled={busy}>
          Cancel
        </button>
      </div>
    </form>
  )
}
