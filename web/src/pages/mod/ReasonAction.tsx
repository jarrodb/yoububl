import { useEffect, useId, useRef, useState } from 'react'
import type { SubmitEvent } from 'react'
import type { ApiProblem, Outcome } from '../../api/saved'
import { REASON_MAX, checkReason } from './reason'

interface ReasonActionProps {
  /** The button that opens the field. */
  label: string
  /** Its accessible name when many of the same sit on one page. */
  ariaLabel?: string
  /** The button that sends it. */
  confirmLabel: string
  busyLabel: string
  /** True: a reason must be given. False: it may be left empty. 'none': no field, the button acts at once. */
  reason: boolean | 'none'
  /** Tells the person what the reason is for. */
  prompt?: string
  tone?: 'danger' | 'primary' | 'plain'
  run: (reason: string) => Promise<Outcome<unknown>>
  /** The action went through. */
  onDone: () => void
  /** The server says the item moved on (409 stale): the item refreshes and shows why. */
  onStale: (problem: ApiProblem) => void
  /** Words for any other refusal; the server's detail when this returns null. */
  failure?: (problem: ApiProblem) => string | null
}

/**
 * One moderator action on one item: a button that opens a reason field in
 * place (or acts at once when no reason is asked), then sends. Never a dialog.
 */
export function ReasonAction({
  label,
  ariaLabel,
  confirmLabel,
  busyLabel,
  reason: askReason,
  prompt,
  tone = 'plain',
  run,
  onDone,
  onStale,
  failure,
}: ReasonActionProps) {
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const [touched, setTouched] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const field = useRef<HTMLTextAreaElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const alive = useRef(true)
  const moved = useRef(false)
  const id = useId()

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  // Focus goes into the field when it opens and back to the button when it closes without sending.
  useEffect(() => {
    if (open) field.current?.focus()
    else if (moved.current) trigger.current?.focus()
    moved.current = true
  }, [open])

  const required = askReason === true
  const invalid = touched ? checkReason(text, required) : null

  async function send(value: string) {
    if (busy) return
    setBusy(true)
    setError(null)
    const out = await run(value.trim())
    if (!alive.current) return
    if (out.ok) {
      // The item may stay, or come back if it is reported again: the form starts over.
      setBusy(false)
      setOpen(false)
      setText('')
      setTouched(false)
      onDone()
      return
    }
    setBusy(false)
    if (out.problem.status === 409 && out.problem.code === 'stale') {
      onStale(out.problem)
      return
    }
    setError(
      failure?.(out.problem) ??
        (out.problem.status === 0 ? 'That did not work. Check your connection.' : (out.problem.detail ?? 'That did not work. Try again.')),
    )
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    setTouched(true)
    if (checkReason(text, required) !== null) {
      field.current?.focus()
      return
    }
    await send(text)
  }

  const buttonClass = tone === 'danger' ? 'button button-danger' : tone === 'primary' ? 'button button-primary' : 'button'

  if (askReason === 'none') {
    return (
      <span className="reason-action">
        <button
          type="button"
          className={buttonClass}
          aria-label={ariaLabel}
          disabled={busy}
          onClick={() => {
            void send('')
          }}
        >
          {busy ? busyLabel : label}
        </button>
        {error && (
          <span className="form-error" role="alert">
            {error}
          </span>
        )}
      </span>
    )
  }

  if (!open) {
    return (
      <button
        ref={trigger}
        type="button"
        className="button"
        aria-label={ariaLabel}
        onClick={() => {
          setOpen(true)
        }}
      >
        {label}
      </button>
    )
  }

  return (
    <form className="reason-form" onSubmit={(e) => void submit(e)} noValidate aria-label={ariaLabel ?? label}>
      <div className="field">
        <label htmlFor={id}>{prompt ?? (required ? 'Reason' : 'Reason (optional)')}</label>
        <textarea
          ref={field}
          id={id}
          className="text-input"
          rows={2}
          maxLength={REASON_MAX}
          value={text}
          aria-invalid={invalid ? true : undefined}
          aria-describedby={`${id}-note`}
          onChange={(e) => {
            setText(e.target.value)
            setError(null)
          }}
        />
        <p id={`${id}-note`} className={invalid ? 'form-error' : 'field-note'} role={invalid ? 'alert' : undefined}>
          {invalid ?? `${String(text.length)} of ${String(REASON_MAX)}`}
        </p>
      </div>
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <div className="form-actions">
        <button type="submit" className={buttonClass} disabled={busy}>
          {busy ? busyLabel : confirmLabel}
        </button>
        <button
          type="button"
          className="button"
          disabled={busy}
          onClick={() => {
            setOpen(false)
            setText('')
            setTouched(false)
            setError(null)
          }}
        >
          Cancel
        </button>
      </div>
    </form>
  )
}
