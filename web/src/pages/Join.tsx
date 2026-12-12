import { useAuth0 } from '@auth0/auth0-react'
import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { boardPath, joinInvite } from '../api/boards'
import type { ApiProblem } from '../api/saved'
import { useInvite } from '../api/useInvite'
import { useSignIn } from '../auth/actions'
import { EmptyState } from '../shell/EmptyState'
import { usePageTitle } from '../shell/usePageTitle'
import { formatDate, memberCount } from './board/format'

const GONE = 'This invite expired or was revoked. Ask the board owner for a new link.'

/** Words for a refused join, or that the invite is gone. */
function refusal(problem: ApiProblem): { gone: true } | { message: string } {
  switch (problem.code) {
    case 'invite_gone':
      return { gone: true }
    case 'board_full':
      return { message: 'This board is full. Ask the owner to make room.' }
    case 'handle_required':
      return { message: 'Pick a handle first, then join.' }
  }
  if (problem.status === 404) return { gone: true }
  if (problem.status === 401) return { message: 'Your session ended. Sign in again, then join.' }
  if (problem.status === 0) return { message: 'Joining did not work. Check your connection.' }
  return { message: problem.detail ?? 'Joining did not work. Try again.' }
}

export function Join() {
  const { token = '' } = useParams()
  const { isLoading, isAuthenticated } = useAuth0()
  const signIn = useSignIn()
  const navigate = useNavigate()
  const invite = useInvite(token, !isLoading, isAuthenticated)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  // The token came back as gone while joining: the invite was revoked since the page loaded.
  const [revoked, setRevoked] = useState(false)
  const alive = useRef(true)
  usePageTitle(invite.status === 'ready' ? `Join ${invite.invite.board.name}` : 'Join a board')

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  if (invite.status === 'loading') {
    return (
      <p className="status status-fill" role="status">
        Loading invite…
      </p>
    )
  }
  if (invite.status === 'error') {
    return <EmptyState title="The invite did not load">The server did not answer. Reload to try again.</EmptyState>
  }
  if (invite.status === 'gone' || revoked) {
    return <EmptyState title="Invite not available">{GONE}</EmptyState>
  }

  const { board, expires_at: expires, member } = invite.invite
  // The preview names the board's address for a member only; without it the list of boards is the way in.
  const openPath = board.id ? boardPath(board.id) : '/boards'

  async function join() {
    if (busy) return
    if (!isAuthenticated) {
      // Back here after sign-in, where Join is one click.
      void signIn(`/join/${token}`)
      return
    }
    setBusy(true)
    setError(null)
    // An existing member's join answers with the board and changes nothing, which is how Open board finds its id.
    const out = await joinInvite(token)
    if (!alive.current) return
    if (out.ok) {
      void navigate(boardPath(out.data.id), { replace: true })
      return
    }
    setBusy(false)
    const words = refusal(out.problem)
    if ('gone' in words) setRevoked(true)
    else setError(words.message)
  }

  return (
    <div className="column">
      <div className="page-head">
        <h1>{board.name}</h1>
      </div>
      <p className="join-facts">
        {board.owner_handle ? `Owned by @${board.owner_handle}` : 'A private board'}
        <span aria-hidden="true"> · </span>
        <span className="visually-hidden">, </span>
        {memberCount(board.member_count)}
      </p>
      {member ? (
        <p className="page-note">You are already a member of this board.</p>
      ) : (
        <p className="page-note">Members make memes for each other. Nobody else can open them. This invite works until {formatDate(expires)}.</p>
      )}
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <div className="form-actions join-actions">
        {member ? (
          // A member needs no join call, which a suspended member or an owner without a handle would be refused.
          <Link to={openPath} className="button button-primary">
            Open board
          </Link>
        ) : (
          <button
            type="button"
            className="button button-primary"
            disabled={busy}
            onClick={() => {
              void join()
            }}
          >
            {busy ? 'Joining' : 'Join board'}
          </button>
        )}
      </div>
      {!isAuthenticated && <p className="field-note">You will sign in first, then come back here to join.</p>}
    </div>
  )
}
