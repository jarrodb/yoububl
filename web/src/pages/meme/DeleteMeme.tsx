import { useEffect, useId, useRef, useState } from 'react'
import { removeMeme } from '../../api/saved'

interface DeleteMemeProps {
  id: string
  /** The accessible name of the trigger, so a list of them tells the memes apart. */
  label?: string
  onDeleted: () => void
}

/** Delete with a confirmation in place of the button, never a dialog. */
export function DeleteMeme({ id, label = 'Delete', onDeleted }: DeleteMemeProps) {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const cancelButton = useRef<HTMLButtonElement>(null)
  const moved = useRef(false)
  const alive = useRef(true)
  const text = useId()

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  // Focus goes to the safe choice when the question opens and back to the trigger when it closes.
  useEffect(() => {
    if (open) cancelButton.current?.focus()
    else if (moved.current) trigger.current?.focus()
    moved.current = true
  }, [open])

  async function confirm() {
    if (busy) return
    setBusy(true)
    setError(null)
    const out = await removeMeme(id)
    if (!alive.current) return
    if (out.ok || out.problem.status === 404) {
      onDeleted()
      return
    }
    setBusy(false)
    setError(out.problem.status === 0 ? 'The meme could not be deleted. Check your connection.' : 'The meme could not be deleted. Try again.')
  }

  if (!open) {
    return (
      <button
        ref={trigger}
        type="button"
        className="button"
        aria-label={label}
        onClick={() => {
          setOpen(true)
        }}
      >
        Delete
      </button>
    )
  }
  return (
    <div className="confirm" role="group" aria-describedby={text}>
      <p id={text}>Delete this meme? Its link stops working.</p>
      <div className="form-actions">
        <button
          type="button"
          className="button button-danger"
          disabled={busy}
          onClick={() => {
            void confirm()
          }}
        >
          {busy ? 'Deleting' : 'Delete meme'}
        </button>
        <button
          ref={cancelButton}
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
