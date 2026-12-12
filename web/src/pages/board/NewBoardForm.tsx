import { useEffect, useId, useRef, useState } from 'react'
import type { SubmitEvent } from 'react'
import { createBoard } from '../../api/boards'
import type { ApiProblem } from '../../api/saved'
import type { Board } from '../../api/boards'
import { NAME_MAX, checkName } from './names'

function refusal(problem: ApiProblem): string {
  switch (problem.code) {
    case 'bad_name':
      return `Use 1 to ${String(NAME_MAX)} characters, with no control characters.`
    case 'board_limit':
      return 'You own the most boards allowed (20). Delete one to make another.'
  }
  if (problem.status === 401) return 'Your session ended. Sign in again, then create the board.'
  if (problem.status === 0) return 'The board could not be created. Check your connection.'
  return problem.detail ?? 'The board could not be created. Try again.'
}

interface NewBoardFormProps {
  onCreated: (board: Board) => void
  onCancel: () => void
}

/** Name and Create, in place of the New board button. */
export function NewBoardForm({ onCreated, onCancel }: NewBoardFormProps) {
  const [name, setName] = useState('')
  const [touched, setTouched] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const alive = useRef(true)
  const id = useId()
  const noteId = `${id}-note`

  useEffect(() => {
    alive.current = true
    input.current?.focus()
    return () => {
      alive.current = false
    }
  }, [])

  const invalid = touched ? checkName(name) : null
  const shown = error ?? invalid

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    if (busy) return
    setTouched(true)
    if (checkName(name) !== null) {
      input.current?.focus()
      return
    }
    setBusy(true)
    setError(null)
    const out = await createBoard(name.trim())
    if (!alive.current) return
    if (out.ok) {
      onCreated(out.data)
      return
    }
    setBusy(false)
    setError(refusal(out.problem))
    input.current?.focus()
  }

  return (
    <form className="form new-board" onSubmit={(e) => void submit(e)} noValidate aria-label="New board">
      <div className="field">
        <label htmlFor={id}>Board name</label>
        <input
          ref={input}
          id={id}
          className="text-input"
          type="text"
          value={name}
          maxLength={NAME_MAX}
          autoComplete="off"
          aria-invalid={shown ? true : undefined}
          aria-describedby={noteId}
          onChange={(e) => {
            setName(e.target.value)
            setError(null)
          }}
          onBlur={() => {
            if (name !== '') setTouched(true)
          }}
        />
        <p id={noteId} className={shown ? 'form-error' : 'field-note'} role={shown ? 'alert' : undefined}>
          {shown ?? `Up to ${String(NAME_MAX)} characters. Only members can see what is in it.`}
        </p>
      </div>
      <div className="form-actions">
        <button type="submit" className="button button-primary" disabled={busy}>
          {busy ? 'Creating' : 'Create board'}
        </button>
        <button type="button" className="button" onClick={onCancel} disabled={busy}>
          Cancel
        </button>
      </div>
    </form>
  )
}
