import { Link } from 'react-router'
import { creditLine, useSources } from '../api/sources'
import { EmptyState } from '../shell/EmptyState'
import { useLoadMore } from '../shell/useLoadMore'
import { usePageTitle } from '../shell/usePageTitle'

export function Make() {
  usePageTitle('Make')
  const { state, more } = useSources()
  const sentinel = useLoadMore<HTMLDivElement>(
    state.status === 'ready' && state.next !== null && !state.loadingMore,
    more,
  )

  return (
    <>
      <div className="page-head">
        <h1>Make</h1>
        {state.status === 'ready' && <p className="page-note">Pick a panel, then type into its bubbles.</p>}
      </div>

      {state.status === 'loading' && <p className="status status-fill">Loading panels…</p>}

      {state.status === 'error' && (
        <EmptyState title="Panels did not load">The server did not answer. Reload to try again.</EmptyState>
      )}

      {state.status === 'ready' && state.items.length === 0 && (
        <EmptyState
          title="No panels yet"
          action={
            <Link to="/upload" className="button">
              Upload a panel
            </Link>
          }
        >
          Panels appear here once a moderator approves them.
        </EmptyState>
      )}

      {state.items.length > 0 && (
        <ul className="panel-grid">
          {state.items.map((s) => (
            <li key={s.id}>
              <Link to={`/make/${s.id}`} className="panel-tile">
                <img
                  src={s.thumb}
                  alt={s.title}
                  width={s.width}
                  height={s.height}
                  loading="lazy"
                  decoding="async"
                />
                <span className="panel-tile-credit">{creditLine(s)}</span>
              </Link>
            </li>
          ))}
        </ul>
      )}

      {state.status === 'ready' && state.next && (
        <div className="more" ref={sentinel}>
          {state.loadingMore ? (
            <p className="status">Loading more panels…</p>
          ) : (
            <button type="button" className="button" onClick={more}>
              More panels
            </button>
          )}
        </div>
      )}
    </>
  )
}
