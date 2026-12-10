import { useId, useRef, useState } from 'react'
import type { SubmitEvent } from 'react'
import { setMyHandle } from '../client'
import type { Me } from '../client'
import { handleErrorMessage, validateHandle } from './handle'

interface HandleFormProps {
  label: string
  submitLabel: string
  initial?: string
  primary?: boolean
  /** Locks the field and button, with `hint` saying why. */
  locked?: boolean
  hint?: string
  onSaved: (me: Me) => void
}

const DEFAULT_HINT = '3 to 20 characters: a to z, 0 to 9, and underscore.'

export function HandleForm({ label, submitLabel, initial = '', primary = false, locked = false, hint, onSaved }: HandleFormProps) {
  const [value, setValue] = useState(initial)
  const [touched, setTouched] = useState(false)
  const [serverError, setServerError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const id = useId()
  const noteId = `${id}-note`

  const invalid = touched ? validateHandle(value) : null
  const error = serverError ?? invalid

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    if (saving || locked) return
    setTouched(true)
    if (validateHandle(value) !== null) {
      input.current?.focus()
      return
    }
    setSaving(true)
    setServerError(null)
    try {
      const res = await setMyHandle({ body: { handle: value } })
      if (res.data) onSaved(res.data)
      else {
        setServerError(handleErrorMessage(res.error))
        input.current?.focus()
      }
    } catch {
      setServerError('The handle could not be saved. Check your connection.')
    } finally {
      setSaving(false)
    }
  }

  return (
    <form className="form" onSubmit={(e) => void submit(e)} noValidate>
      <div className="field">
        <label htmlFor={id}>{label}</label>
        <input
          ref={input}
          id={id}
          className="text-input"
          type="text"
          name="handle"
          value={value}
          disabled={locked}
          autoCapitalize="none"
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
          aria-invalid={error ? true : undefined}
          aria-describedby={noteId}
          onChange={(e) => {
            setValue(e.target.value.toLowerCase())
            setServerError(null)
          }}
          onBlur={() => {
            if (value !== '' || touched) setTouched(true)
          }}
        />
        {error ? (
          <p id={noteId} className="form-error" role="alert">
            {error}
          </p>
        ) : (
          <p id={noteId} className="field-note">
            {hint ?? DEFAULT_HINT}
          </p>
        )}
      </div>
      <button type="submit" className={primary ? 'button button-primary' : 'button'} disabled={saving || locked}>
        {saving ? 'Saving' : submitLabel}
      </button>
    </form>
  )
}
