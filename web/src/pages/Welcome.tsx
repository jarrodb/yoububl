import { Navigate, useLocation } from 'react-router'
import { HandleForm } from '../account/HandleForm'
import { useMe } from '../auth/me-context'
import { safeReturnTo } from '../auth/paths'
import { usePageTitle } from '../shell/usePageTitle'

function returnToFrom(state: unknown): string {
  if (typeof state === 'object' && state !== null && 'returnTo' in state) return safeReturnTo(state.returnTo)
  return '/'
}

export function Welcome() {
  usePageTitle('Pick a handle')
  const { me, loading, error, refresh, update } = useMe()
  const state: unknown = useLocation().state
  const returnTo = returnToFrom(state)

  // A handle is set: the first save, or a visit by someone who has one.
  if (me?.handle) return <Navigate to={returnTo} replace />

  return (
    <div className="column">
      <div className="page-head">
        <h1>Pick a handle</h1>
      </div>
      {me ? (
        <>
          <p className="page-note intro">It shows on the memes you post. You can change it once every 30 days.</p>
          <HandleForm label="Handle" submitLabel="Continue" primary onSaved={update} />
        </>
      ) : error ? (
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
