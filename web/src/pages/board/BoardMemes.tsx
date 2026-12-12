import { useCallback } from 'react'
import { Link } from 'react-router'
import { fetchBoardMemes } from '../../api/boards'
import { usePaged } from '../../api/paged'
import { GRID_SIZES, canShowImage, imageFallback, imageSrcSet, memePath } from '../../api/saved'
import type { MemeDetail } from '../../api/saved'
import { creditLine } from '../../api/sources'
import { EmptyState } from '../../shell/EmptyState'
import { useLoadMore } from '../../shell/useLoadMore'
import { useSignedImages } from '../../shell/useSignedImages'
import { formatDate } from './format'

const PAGE = 12

/** The board's memes, newest first, with signed image URLs kept fresh. */
export function BoardMemes({ boardId }: { boardId: string }) {
  const fetchPage = useCallback(
    async (cursor: string | null, signal?: AbortSignal) => {
      const out = await fetchBoardMemes(boardId, cursor, PAGE, signal)
      if (!out.ok) throw new Error('memes did not load')
      return out.data
    },
    [boardId],
  )
  const { state, more, refresh } = usePaged<MemeDetail>(fetchPage)
  const sentinel = useLoadMore<HTMLDivElement>(state.status === 'ready' && state.next !== null && !state.loadingMore, more)
  // Image links last ten minutes: fetch the pages again after a long absence or when one image fails.
  const onImageError = useSignedImages(() => {
    void refresh()
  })

  return (
    <>
      {state.status === 'loading' && (
        <p className="status status-fill" role="status">
          Loading…
        </p>
      )}
      {state.status === 'error' && (
        <EmptyState title="The memes did not load">The server did not answer. Reload to try again.</EmptyState>
      )}
      {state.status === 'ready' && state.items.length === 0 && !state.next && (
        <EmptyState title="No memes yet">Make the first one. Only members of this board can open it.</EmptyState>
      )}

      {state.items.length > 0 && (
        <ol className="meme-grid">
          {state.items.map((m, i) => {
            const by = m.author.handle ? `@${m.author.handle}` : 'a member'
            return (
              <li key={m.id} className="meme-item">
                <Link
                  to={memePath(m.id)}
                  className="feed-panel"
                  aria-label={`Open meme by ${by}, ${formatDate(m.created_at)}`}
                >
                  {canShowImage(m) ? (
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
                      onError={onImageError}
                    />
                  ) : (
                    <span className="meme-gone" style={{ aspectRatio: `${String(m.width)} / ${String(m.height)}` }}>
                      {m.status === 'hidden' ? 'Hidden' : m.status === 'removed' ? 'Removed' : 'Unavailable'}
                    </span>
                  )}
                </Link>
                <p className="meme-meta">
                  <span>{by}</span>
                  <span>{creditLine(m.source)}</span>
                </p>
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
    </>
  )
}
