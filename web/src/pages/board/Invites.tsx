import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { INVITE_DAYS, createInvite, fetchInvites, revokeInvite } from '../../api/boards'
import type { InviteCreated, InviteDays, InviteItem } from '../../api/boards'
import type { ApiProblem } from '../../api/saved'
import { CopyButton } from '../../shell/CopyButton'
import { formatDate } from './format'

function refusal(problem: ApiProblem): string {
  if (problem.code === 'invite_limit') return 'This board has the most open links allowed (20). Revoke one first.'
  if (problem.code === 'bad_expiry') return 'Choose 1, 7 or 30 days.'
  if (problem.status === 403 && problem.detail) return problem.detail
  if (problem.status === 0) return 'That did not work. Check your connection.'
  return problem.detail ?? 'That did not work. Try again.'
}

const dayLabel = (n: InviteDays): string => (n === 1 ? '1 day' : `${String(n)} days`)

/** The owner's invite links: make one, copy it once, see the open ones, revoke. */
export function Invites({ boardId }: { boardId: string }) {
  const [days, setDays] = useState<InviteDays>(7)
  const [open, setOpen] = useState<InviteItem[] | null>(null)
  const [loadError, setLoadError] = useState(false)
  const [fresh, setFresh] = useState<InviteCreated | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [revoking, setRevoking] = useState<string | null>(null)
  const name = useId()
  const urlField = useRef<HTMLInputElement>(null)
  const alive = useRef(true)
  // Links made here before the first list answer lands; that answer may predate them, so they are merged back in.
  const made = useRef<InviteItem[]>([])

  const load = useCallback(
    (signal?: AbortSignal) => {
      void fetchInvites(boardId, signal).then((out) => {
        if (signal?.aborted) return
        if (out.ok) {
          const items = out.data.items ?? []
          const missing = made.current.filter((m) => !items.some((i) => i.id === m.id))
          setOpen([...missing, ...items])
        }
        else setLoadError(true)
      })
    },
    [boardId],
  )

  useEffect(() => {
    alive.current = true
    const abort = new AbortController()
    load(abort.signal)
    return () => {
      alive.current = false
      abort.abort()
    }
  }, [load])

  async function create() {
    if (busy) return
    setBusy(true)
    setError(null)
    const out = await createInvite(boardId, days)
    if (!alive.current) return
    setBusy(false)
    if (!out.ok) {
      setError(refusal(out.problem))
      return
    }
    setFresh(out.data)
    const item = { id: out.data.id, created_at: new Date().toISOString(), expires_at: out.data.expires_at }
    made.current = [item, ...made.current]
    setOpen((cur) => [item, ...(cur ?? [])])
  }

  async function revoke(invite: InviteItem) {
    if (revoking) return
    setRevoking(invite.id)
    setError(null)
    const out = await revokeInvite(boardId, invite.id)
    if (!alive.current) return
    setRevoking(null)
    if (!out.ok && out.problem.status !== 404) {
      setError(refusal(out.problem))
      return
    }
    made.current = made.current.filter((i) => i.id !== invite.id)
    setOpen((cur) => (cur ?? []).filter((i) => i.id !== invite.id))
    setFresh((cur) => (cur?.id === invite.id ? null : cur))
  }

  return (
    <section className="board-section" aria-labelledby={`${name}-title`}>
      <h2 id={`${name}-title`}>Invite links</h2>
      <p className="page-note">Anyone with a link can join until it expires or you revoke it. Revoking does not remove people who joined.</p>

      <div className="invite-make">
        <div className="added-control">
          <span className="added-control-label" id={`${name}-days`}>
            Expires after
          </span>
          <div className="segmented" role="radiogroup" aria-labelledby={`${name}-days`}>
            {INVITE_DAYS.map((d) => (
              <label key={d}>
                <input
                  type="radio"
                  name={`${name}-days`}
                  value={d}
                  checked={days === d}
                  onChange={() => {
                    setDays(d)
                  }}
                />
                <span>{dayLabel(d)}</span>
              </label>
            ))}
          </div>
        </div>
        <button
          type="button"
          className="button"
          disabled={busy}
          onClick={() => {
            void create()
          }}
        >
          {busy ? 'Creating' : 'Create link'}
        </button>
      </div>

      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}

      {fresh && (
        <div className="invite-new">
          <div className="field">
            <label htmlFor={`${name}-url`}>New invite link</label>
            <input
              ref={urlField}
              id={`${name}-url`}
              className="text-input"
              type="text"
              readOnly
              value={fresh.url}
              onFocus={(e) => {
                e.currentTarget.select()
              }}
            />
          </div>
          <div className="form-actions">
            <CopyButton text={fresh.url} fallback={urlField} primary />
            <button
              type="button"
              className="button"
              onClick={() => {
                setFresh(null)
              }}
            >
              Done
            </button>
          </div>
          <p className="field-note">Copy it now. This link is shown once and works until {formatDate(fresh.expires_at)}.</p>
        </div>
      )}

      {loadError && <p className="form-error">The open links did not load. Reload to try again.</p>}
      {open !== null && open.length === 0 && !fresh && <p className="page-note">No open links.</p>}
      {open !== null && open.length > 0 && (
        <ul className="plain-list" aria-label="Open invite links">
          {open.map((i) => (
            <li key={i.id}>
              <span>Expires {formatDate(i.expires_at)}</span>
              <button
                type="button"
                className="button"
                disabled={revoking === i.id}
                aria-label={`Revoke the link that expires ${formatDate(i.expires_at)}`}
                onClick={() => {
                  void revoke(i)
                }}
              >
                {revoking === i.id ? 'Revoking' : 'Revoke'}
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
