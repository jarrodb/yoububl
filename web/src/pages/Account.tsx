import { useEffect, useId, useRef, useState } from 'react'
import type { SubmitEvent } from 'react'
import { HandleForm } from '../account/HandleForm'
import { useSignOut } from '../auth/actions'
import { useMe } from '../auth/me-context'
import { problemDetail } from '../auth/problem'
import { deleteMe } from '../client'
import { usePageTitle } from '../shell/usePageTitle'

const roles = { user: 'User', moderator: 'Moderator', admin: 'Admin' } as const

function formatDate(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, { dateStyle: 'medium' })
}

export function Account() {
  usePageTitle('Account')
  const { me, loading, error, refresh, update } = useMe()
  const [now] = useState(Date.now)

  if (!me) {
    return (
      <div className="column">
        <div className="page-head">
          <h1>Account</h1>
        </div>
        {error ? (
          <div className="form">
            <p className="form-error" role="alert">
              {error}
            </p>
            <button type="button" className="button" onClick={refresh}>
              Try again
            </button>
          </div>
        ) : (
          loading && (
            <p className="status" role="status">
              Loading
            </p>
          )
        )}
      </div>
    )
  }

  const handle = me.handle ?? ''
  // The API sends null when the handle can change now; a past time means the same.
  const waitUntil = me.handle_changeable_at && new Date(me.handle_changeable_at).getTime() > now ? me.handle_changeable_at : null

  return (
    <div className="column">
      <div className="page-head">
        <h1>Account</h1>
      </div>

      <dl className="facts">
        <div>
          <dt>Handle</dt>
          <dd>{handle || 'None yet'}</dd>
        </div>
        {me.role !== 'user' && (
          <div>
            <dt>Role</dt>
            <dd>{roles[me.role]}</dd>
          </div>
        )}
      </dl>

      <section className="section" aria-labelledby="change-handle">
        <h2 id="change-handle">Change handle</h2>
        <HandleForm
          key={handle}
          label="New handle"
          submitLabel="Change handle"
          initial={handle}
          locked={waitUntil !== null || me.status === 'suspended'}
          hint={waitUntil ? `You can change your handle again on ${formatDate(waitUntil)}.` : undefined}
          onSaved={update}
        />
      </section>

      <DeleteAccount handle={handle} />
    </div>
  )
}

function DeleteAccount({ handle }: { handle: string }) {
  const signOut = useSignOut()
  const [open, setOpen] = useState(false)
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const id = useId()
  // Moves focus into the confirmation when it opens and back out when it closes.
  const moved = useRef(false)

  useEffect(() => {
    if (open) input.current?.focus()
    else if (moved.current) trigger.current?.focus()
    moved.current = true
  }, [open])

  // An account that never picked a handle confirms with the word itself.
  const phrase = handle || 'delete'
  const matches = typed.trim().toLowerCase() === phrase

  async function confirm(event: SubmitEvent) {
    event.preventDefault()
    if (!matches || busy) return
    setBusy(true)
    setError(null)
    try {
      const res = await deleteMe()
      if (res.error) {
        setError(problemDetail(res.error, 'The account could not be deleted. Try again.'))
        setBusy(false)
        return
      }
      await signOut()
    } catch {
      setError('The account could not be deleted. Check your connection.')
      setBusy(false)
    }
  }

  function cancel() {
    setOpen(false)
    setTyped('')
    setError(null)
  }

  return (
    <section className="section" aria-labelledby="delete-account">
      <h2 id="delete-account">Delete account</h2>
      <p className="page-note intro">Removes your account and your memes. This cannot be undone.</p>
      {open ? (
        <form className="form" onSubmit={(e) => void confirm(e)} noValidate>
          <div className="field">
            <label htmlFor={id}>
              Type <strong>{phrase}</strong> to confirm
            </label>
            <input
              ref={input}
              id={id}
              className="text-input"
              type="text"
              value={typed}
              autoCapitalize="none"
              autoComplete="off"
              autoCorrect="off"
              spellCheck={false}
              onChange={(e) => {
                setTyped(e.target.value)
              }}
            />
          </div>
          {error && (
            <p className="form-error" role="alert">
              {error}
            </p>
          )}
          <div className="form-actions">
            <button type="submit" className="button button-danger" disabled={!matches || busy}>
              {busy ? 'Deleting' : 'Delete account'}
            </button>
            <button type="button" className="button" onClick={cancel} disabled={busy}>
              Cancel
            </button>
          </div>
        </form>
      ) : (
        <button
          ref={trigger}
          type="button"
          className="button"
          onClick={() => {
            setOpen(true)
          }}
        >
          Delete account
        </button>
      )}
    </section>
  )
}
