import { useEffect, useId, useRef, useState } from 'react'
import type { SubmitEvent } from 'react'
import { appeal } from '../../api/moderation'
import type { MemeAppeal } from '../../api/moderation'
import type { ApiProblem, MemeDetail } from '../../api/saved'
import { formatWhen } from '../mod/format'
import { NOTE_MAX, checkNote } from './note'

type Moderation = NonNullable<MemeDetail['moderation']>

function refusal(problem: ApiProblem): string {
  switch (problem.code) {
    case 'bad_note':
      return `Write a note of 1 to ${String(NOTE_MAX)} characters.`
    case 'already_appealed':
      return 'This was already appealed.'
    case 'not_appealable':
      return 'This can no longer be appealed.'
  }
  if (problem.status === 404) return 'This meme is no longer available.'
  if (problem.status === 401) return 'Your session ended. Sign in again, then appeal.'
  if (problem.status === 0) return 'The appeal did not go through. Check your connection.'
  return problem.detail ?? 'The appeal did not go through. Try again.'
}

/** What the moderator did, in a line. An automatic hide already says it all in its reason. */
function actionLine(m: Moderation): string {
  if (m.action === 'auto_hide') return m.reason ?? 'Hidden after reports while a moderator looks at it.'
  const head = m.action === 'hide' ? 'Hidden by a moderator.' : 'Removed by a moderator.'
  return m.reason ? `${head} ${m.reason}` : head
}

function appealLine(a: MemeAppeal): string {
  switch (a.status) {
    case 'pending':
      return `Appeal sent ${formatWhen(a.created_at)}. A moderator will decide.`
    case 'upheld':
      return a.decision_reason ? `Appeal decided: the decision stands. ${a.decision_reason}` : 'Appeal decided: the decision stands.'
    case 'reversed':
      return a.decision_reason ? `Appeal accepted. ${a.decision_reason}` : 'Appeal accepted.'
  }
}

/** Said when a moderator replaced the decision the author was reading. */
export const SUPERSEDED = 'A moderator has changed this decision since you opened the page. The latest one is shown here. Appeal it if you still want to.'

interface ModerationNoticeProps {
  memeId: string
  moderation: Moderation
  /** The meme is out of date: fetch it again. A line to show goes with it when the author needs to know why. */
  onStale: (line?: string) => void
  /** What the page has to say about the decision after a refetch, such as that it changed. */
  notice?: string | null
}

/**
 * For the author of a hidden or removed meme: what was done and why, then one
 * appeal with a note, then where the appeal stands.
 */
export function ModerationNotice({ memeId, moderation, onStale, notice = null }: ModerationNoticeProps) {
  const [sent, setSent] = useState<MemeAppeal | null>(null)
  const [open, setOpen] = useState(false)
  const [note, setNote] = useState('')
  const [touched, setTouched] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const field = useRef<HTMLTextAreaElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const status = useRef<HTMLParagraphElement>(null)
  const moved = useRef(false)
  const alive = useRef(true)
  const id = useId()

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  useEffect(() => {
    if (open) field.current?.focus()
    else if (moved.current && !sent) trigger.current?.focus()
    moved.current = true
  }, [open, sent])

  // Focus follows the form that just went away.
  useEffect(() => {
    if (sent) status.current?.focus()
  }, [sent])

  const current = sent ?? moderation.appeal
  const canAppeal = moderation.can_appeal && !sent
  const invalid = touched ? checkNote(note) : null

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    setTouched(true)
    if (checkNote(note) !== null) {
      field.current?.focus()
      return
    }
    if (busy) return
    setBusy(true)
    setError(null)
    const out = await appeal(memeId, moderation.action_id, note.trim())
    if (!alive.current) return
    setBusy(false)
    if (out.ok) {
      setSent(out.data)
      setOpen(false)
      return
    }
    if (out.problem.status === 409 && out.problem.code === 'stale') {
      // Nothing was filed: a newer decision replaced the one shown. Fetch it, so the author reads it before appealing.
      setOpen(false)
      onStale(SUPERSEDED)
      return
    }
    setError(refusal(out.problem))
    if (out.problem.code === 'already_appealed' || out.problem.code === 'not_appealable') onStale()
  }

  return (
    <section className="moderation" aria-label="Moderation">
      {notice && canAppeal && (
        <p role="status" className="field-note">
          {notice}
        </p>
      )}
      <p>{actionLine(moderation)}</p>
      {current && (
        <p ref={status} role="status" tabIndex={-1}>
          {appealLine(current)}
        </p>
      )}
      {canAppeal &&
        (open ? (
          <form className="form report" onSubmit={(e) => void submit(e)} noValidate aria-label="Appeal">
            <div className="field">
              <label htmlFor={id}>Note for the moderator</label>
              <textarea
                ref={field}
                id={id}
                className="text-input"
                rows={3}
                maxLength={NOTE_MAX}
                value={note}
                aria-invalid={invalid ? true : undefined}
                aria-describedby={`${id}-note`}
                onChange={(e) => {
                  setNote(e.target.value)
                  setError(null)
                }}
              />
              <p id={`${id}-note`} className={invalid ? 'form-error' : 'field-note'} role={invalid ? 'alert' : undefined}>
                {invalid ?? `${String(note.length)} of ${String(NOTE_MAX)}. You can appeal once.`}
              </p>
            </div>
            {error && (
              <p className="form-error" role="alert">
                {error}
              </p>
            )}
            <div className="form-actions">
              <button type="submit" className="button button-primary" disabled={busy}>
                {busy ? 'Sending' : 'Send appeal'}
              </button>
              <button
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
          </form>
        ) : (
          <div>
            <button
              ref={trigger}
              type="button"
              className="button"
              onClick={() => {
                setOpen(true)
              }}
            >
              Appeal
            </button>
          </div>
        ))}
    </section>
  )
}
