import { useId } from 'react'
import type { AllBoards } from '../../api/useBoards'

interface SaveToProps {
  boards: AllBoards
  signedIn: boolean
  /** The board it will save to, or null for a link. */
  value: string | null
  /** Why saving to `value` cannot go ahead: the list did not load, or the board is not in it. */
  blocked: 'error' | 'missing' | null
  /** Asks for the boards again. */
  onRetry: () => void
  /** A remix of a board meme saves to that board and nothing else. */
  locked: boolean
  /** The locked board's name, when the boards list has it. */
  lockedName: string | null
  onChange: (board: string | null) => void
}

/** Link or one of the person's boards. */
export function SaveTo({ boards, signedIn, value, blocked, onRetry, locked, lockedName, onChange }: SaveToProps) {
  const id = useId()
  const noteId = `${id}-note`
  const loading = signedIn && (boards.status === 'idle' || boards.status === 'loading')
  const named = value === null ? null : (boards.boards.find((b) => b.id === value)?.name ?? lockedName)
  let note: string
  if (blocked === 'error') note = 'Could not load your boards. Try again, or choose Link.'
  else if (blocked === 'missing' && locked) note = `You are no longer in ${lockedName ?? 'that board'}, so this remix cannot be saved there.`
  else if (blocked === 'missing') note = 'You are not in that board. Choose Link or one of your boards.'
  else if (locked) note = `This remixes a meme in ${lockedName ?? 'a board'}, so it saves there.`
  else if (!signedIn && value !== null) note = 'Sign in to save to a board. Until then this saves as a link.'
  else if (value === null) note = 'Anyone with the link can open it.'
  else note = `Only members of ${named ?? 'the board'} can open it.`

  return (
    <div className="field save-to">
      <label htmlFor={id}>Save to</label>
      <select
        id={id}
        className="text-input"
        value={locked ? (value ?? '') : signedIn ? (value ?? '') : ''}
        disabled={locked || loading}
        aria-describedby={noteId}
        onChange={(e) => {
          onChange(e.target.value === '' ? null : e.target.value)
        }}
      >
        {locked ? (
          <option value={value ?? ''}>{lockedName ?? 'The board'}</option>
        ) : (
          <>
            <option value="">Link</option>
            {/* The chosen board stays selected while it cannot be used, so the picker never shows Link for a board meme. */}
            {blocked !== null && value !== null && !boards.boards.some((b) => b.id === value) && (
              <option value={value}>Board not available</option>
            )}
            {signedIn &&
              boards.boards.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
          </>
        )}
      </select>
      <p id={noteId} className={blocked ? 'form-error' : 'field-note'} role={blocked ? 'alert' : undefined}>
        {loading ? 'Loading your boards…' : note}
      </p>
      {blocked === 'error' && (
        <button type="button" className="button" onClick={onRetry}>
          Try again
        </button>
      )}
    </div>
  )
}
