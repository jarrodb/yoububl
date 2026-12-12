import { useEffect, useId, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import type { ApiProblem, Outcome } from '../../api/saved'

interface ConfirmProps {
  /** The button that opens the question. */
  label: string
  /** Its accessible name, when the visible label is not enough on a page of many. */
  ariaLabel?: string
  question: ReactNode
  confirmLabel: string
  busyLabel: string
  run: () => Promise<Outcome<unknown>>
  onDone: () => void
  failure?: (problem: ApiProblem) => string | null
  /** Treat these statuses as done, such as 404 for something already gone. */
  doneOn?: readonly number[]
  /** Danger for something that cannot be undone; the plain primary button for a request. */
  tone?: 'danger' | 'primary'
}

/** A destructive action asked about in place of its button, never in a dialog. */
export function Confirm({ label, ariaLabel, question, confirmLabel, busyLabel, run, onDone, failure, doneOn = [404], tone = 'danger' }: ConfirmProps) {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const cancel = useRef<HTMLButtonElement>(null)
  const moved = useRef(false)
  const alive = useRef(true)
  const text = useId()

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  // Focus goes to the safe choice when the question opens and back to the button when it closes.
  useEffect(() => {
    if (open) cancel.current?.focus()
    else if (moved.current) trigger.current?.focus()
    moved.current = true
  }, [open])

  async function confirm() {
    if (busy) return
    setBusy(true)
    setError(null)
    const out = await run()
    if (!alive.current) return
    if (out.ok || doneOn.includes(out.problem.status)) {
      onDone()
      return
    }
    setBusy(false)
    setError(
      failure?.(out.problem) ??
        (out.problem.status === 0 ? 'That did not work. Check your connection.' : (out.problem.detail ?? 'That did not work. Try again.')),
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
    <div className="confirm" role="group" aria-describedby={text}>
      <p id={text}>{question}</p>
      <div className="form-actions">
        <button
          type="button"
          className={tone === 'danger' ? 'button button-danger' : 'button button-primary'}
          disabled={busy}
          onClick={() => {
            void confirm()
          }}
        >
          {busy ? busyLabel : confirmLabel}
        </button>
        <button
          ref={cancel}
          type="button"
          className="button"
          disabled={busy}
          onClick={() => {
            setOpen(false)
            setError(null)
          }}
        >
          Cancel
        </button>
      </div>
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
    </div>
  )
}
