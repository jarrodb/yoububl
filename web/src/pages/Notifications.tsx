import { useCallback, useEffect, useRef } from 'react'
import { Link } from 'react-router'
import { fetchNotifications, markRead } from '../api/moderation'
import type { NotificationItem } from '../api/moderation'
import { usePaged } from '../api/paged'
import { useMe } from '../auth/me-context'
import { EmptyState } from '../shell/EmptyState'
import { useLoadMore } from '../shell/useLoadMore'
import { usePageTitle } from '../shell/usePageTitle'
import { formatWhen } from './mod/format'
import { notificationText } from './notifications/words'

const PAGE = 24

function Row({ n }: { n: NotificationItem }) {
  const inner = (
    <>
      <span className="note-text">{notificationText(n)}</span>
      {n.reason && <span className="note-reason">{n.reason}</span>}
      <span className="note-when">{formatWhen(n.created_at)}</span>
    </>
  )
  return (
    <li className="note-item" data-unread={!n.read || undefined}>
      {n.meme_id ? (
        <Link to={`/m/${n.meme_id}`} className="note-link">
          {inner}
        </Link>
      ) : (
        inner
      )}
    </li>
  )
}

/** Decisions about the person's memes, appeals and account, newest first. Opening it marks what it shows as read. */
export function Notifications() {
  usePageTitle('Notifications')
  const { refresh } = useMe()
  const fetchPage = useCallback(async (cursor: string | null, signal?: AbortSignal) => {
    const out = await fetchNotifications(cursor, PAGE, signal)
    if (!out.ok) throw new Error('notifications did not load')
    return out.data
  }, [])
  const { state, more } = usePaged<NotificationItem>(fetchPage)
  const sentinel = useLoadMore<HTMLDivElement>(state.status === 'ready' && state.next !== null && !state.loadingMore, more)

  // What the page shows counts as seen: the unread items on screen are marked read, and more as further pages load.
  // Only the IDs shown are sent, so an item that arrived since the page was opened stays unread.
  const sent = useRef(new Set<string>())
  useEffect(() => {
    if (state.status !== 'ready') return
    const fresh = state.items.filter((n) => !n.read && !sent.current.has(n.id)).map((n) => n.id)
    if (fresh.length === 0) return
    for (const id of fresh) sent.current.add(id)
    void markRead(fresh).then((ok) => {
      if (ok) {
        // The menu's count follows.
        refresh()
      } else {
        // Not marked: a later change of the list tries these again.
        for (const id of fresh) sent.current.delete(id)
      }
    })
  }, [state, refresh])

  return (
    <div className="column">
      <div className="page-head">
        <h1>Notifications</h1>
      </div>
      {state.status === 'loading' && (
        <p className="status status-fill" role="status">
          Loading…
        </p>
      )}
      {state.status === 'error' && <EmptyState title="Notifications did not load">The server did not answer. Reload to try again.</EmptyState>}
      {state.status === 'ready' && state.items.length === 0 && (
        <EmptyState title="Nothing yet">Decisions about your memes, your appeals and your account show up here.</EmptyState>
      )}
      {state.items.length > 0 && (
        <ol className="note-list">
          {state.items.map((n) => (
            <Row key={n.id} n={n} />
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
