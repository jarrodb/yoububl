import { Link } from 'react-router'
import { useMemes } from '../api/memes'
import { creditLine, useSources } from '../api/sources'
import { EmptyState } from '../shell/EmptyState'
import { useLoadMore } from '../shell/useLoadMore'
import { usePageTitle } from '../shell/usePageTitle'

export function Funnies() {
  usePageTitle('Funnies')
  const { state, more } = useMemes()
  const sentinel = useLoadMore<HTMLDivElement>(
    state.status === 'ready' && state.next !== null && !state.loadingMore,
    more,
  )

  return (
    <div className="column">
      <div className="page-head">
        <h1>Funnies</h1>
        <Link to="/make" className="button button-primary">
          Make one
        </Link>
      </div>

      {state.status === 'loading' && <p className="status">Loading…</p>}

      {state.status === 'error' && (
        <EmptyState title="Funnies did not load">The server did not answer. Reload to try again.</EmptyState>
      )}

      {/* No memes yet: the panels waiting for one stand in. */}
      {state.status === 'ready' && state.items.length === 0 && <PanelFeed />}

      {state.items.length > 0 && (
        <ol className="feed">
          {state.items.map((m) => (
            <li key={m.id} className="feed-item">
              <img className="feed-image" src={m.image} alt="" width={m.width} height={m.height} loading="lazy" decoding="async" />
              <div className="feed-meta">
                <span className="feed-credit">{creditLine(m.source)}</span>
                <Link to={`/make/${m.source.id}`} className="button">
                  Make your own
                </Link>
              </div>
            </li>
          ))}
        </ol>
      )}

      {state.status === 'ready' && state.next && (
        <div className="more" ref={sentinel}>
          {state.loadingMore ? (
            <p className="status">Loading more…</p>
          ) : (
            <button type="button" className="button" onClick={more}>
              More
            </button>
          )}
        </div>
      )}
    </div>
  )
}

function PanelFeed() {
  const { state, more } = useSources(12)
  const sentinel = useLoadMore<HTMLDivElement>(
    state.status === 'ready' && state.next !== null && !state.loadingMore,
    more,
  )
  if (state.status === 'ready' && state.items.length === 0) {
    return <EmptyState title="Nothing here yet">Panels appear here once a moderator approves them.</EmptyState>
  }
  return (
    <>
      <ol className="feed">
        {state.items.map((s) => (
          <li key={s.id} className="feed-item">
            <Link to={`/make/${s.id}`} className="feed-panel" aria-label={`Caption ${s.title}`}>
              <img className="feed-image" src={s.image} alt={s.title} width={s.width} height={s.height} loading="lazy" decoding="async" />
            </Link>
            <div className="feed-meta">
              <span className="feed-credit">{creditLine(s)}</span>
              <Link to={`/make/${s.id}`} className="button button-primary">
                Caption this
              </Link>
            </div>
          </li>
        ))}
      </ol>
      {state.status === 'ready' && state.next && (
        <div className="more" ref={sentinel}>
          <button type="button" className="button" onClick={more} disabled={state.loadingMore}>
            More
          </button>
        </div>
      )}
    </>
  )
}
