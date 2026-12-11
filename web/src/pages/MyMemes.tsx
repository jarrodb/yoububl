import { useCallback, useState } from 'react'
import { Link } from 'react-router'
import { GRID_SIZES, fetchMyMemes, imageFallback, imageSrcSet, memePath } from '../api/saved'
import type { MemeDetail } from '../api/saved'
import { usePaged } from '../api/paged'
import { creditLine } from '../api/sources'
import { EmptyState } from '../shell/EmptyState'
import { useLoadMore } from '../shell/useLoadMore'
import { usePageTitle } from '../shell/usePageTitle'
import { DeleteMeme } from './meme/DeleteMeme'

const PAGE = 12

function formatDate(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, { dateStyle: 'medium' })
}

const HIDDEN_REASONS: Record<string, string> = {
  reports: 'Reported by other people. A moderator will review it.',
}

const WITHDRAWN = 'The panel this meme was made from is no longer available.'

function statusLine(m: MemeDetail): string | null {
  if (m.status === 'published') return m.available ? null : WITHDRAWN
  const head = m.status === 'hidden' ? 'Hidden' : 'Removed'
  const reason = m.hidden_reason ? (HIDDEN_REASONS[m.hidden_reason] ?? m.hidden_reason) : null
  return reason ? `${head}. ${reason}` : `${head}.`
}

/** What stands in for an image that is not served. */
function placeholder(m: MemeDetail): string {
  if (m.status === 'hidden') return 'Hidden'
  if (m.status === 'removed') return 'Removed'
  return 'Unavailable'
}

export function MyMemes() {
  usePageTitle('My memes')
  const fetchPage = useCallback(async (cursor: string | null, signal?: AbortSignal) => {
    const out = await fetchMyMemes(cursor, PAGE, signal)
    if (!out.ok) throw new Error('memes did not load')
    return out.data
  }, [])
  const { state, more } = usePaged<MemeDetail>(fetchPage)
  // Deleted here: hidden from the list now, gone from the server already.
  const [gone, setGone] = useState<ReadonlySet<string>>(new Set())
  const sentinel = useLoadMore<HTMLDivElement>(state.status === 'ready' && state.next !== null && !state.loadingMore, more)
  const items = state.items.filter((m) => !gone.has(m.id))

  return (
    <div>
      <div className="page-head">
        <h1>My memes</h1>
        <Link to="/make" className="button button-primary">
          Make one
        </Link>
      </div>

      {state.status === 'loading' && (
        <p className="status status-fill" role="status">
          Loading…
        </p>
      )}
      {state.status === 'error' && (
        <EmptyState title="Your memes did not load">The server did not answer. Reload to try again.</EmptyState>
      )}
      {state.status === 'ready' && items.length === 0 && !state.next && (
        <EmptyState
          title="No memes yet"
          action={
            <Link to="/make" className="button">
              Pick a panel
            </Link>
          }
        >
          Memes you save appear here, newest first, each with a link to send.
        </EmptyState>
      )}

      {items.length > 0 && (
        <ol className="meme-grid">
          {items.map((m, i) => {
            const status = statusLine(m)
            const when = formatDate(m.created_at)
            return (
              <li key={m.id} className="meme-item">
                <Link to={memePath(m.id)} className="feed-panel" aria-label={`Open meme from ${m.source.title}, ${when}`}>
                  {m.available ? (
                    <img
                      className="feed-image"
                      src={imageFallback(m.image)}
                      srcSet={imageSrcSet(m.image, m.width)}
                      sizes={GRID_SIZES}
                      alt=""
                      width={m.width}
                      height={m.height}
                      loading={i < 3 ? 'eager' : 'lazy'}
                      decoding="async"
                    />
                  ) : (
                    <span className="meme-gone" style={{ aspectRatio: `${String(m.width)} / ${String(m.height)}` }}>
                      {placeholder(m)}
                    </span>
                  )}
                </Link>
                <p className="meme-meta">
                  <span>{when}</span>
                  <span>{creditLine(m.source)}</span>
                </p>
                {status && <p className="field-note meme-status">{status}</p>}
                <div className="meme-actions">
                  <DeleteMeme
                    id={m.id}
                    label={`Delete meme from ${m.source.title}, ${when}`}
                    onDeleted={() => {
                      setGone((cur) => new Set(cur).add(m.id))
                    }}
                  />
                </div>
              </li>
            )
          })}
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
