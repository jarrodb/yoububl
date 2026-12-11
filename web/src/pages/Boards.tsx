import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { boardPath, fetchMyBoards } from '../api/boards'
import type { Board } from '../api/boards'
import { usePaged } from '../api/paged'
import { EmptyState } from '../shell/EmptyState'
import { useLoadMore } from '../shell/useLoadMore'
import { usePageTitle } from '../shell/usePageTitle'
import { memberCount } from './board/format'
import { NewBoardForm } from './board/NewBoardForm'

const PAGE = 24

export function Boards() {
  usePageTitle('Boards')
  const navigate = useNavigate()
  const fetchPage = useCallback(async (cursor: string | null, signal?: AbortSignal) => {
    const out = await fetchMyBoards(cursor, PAGE, signal)
    if (!out.ok) throw new Error('boards did not load')
    return out.data
  }, [])
  const { state, more } = usePaged<Board>(fetchPage)
  const sentinel = useLoadMore<HTMLDivElement>(state.status === 'ready' && state.next !== null && !state.loadingMore, more)
  const [creating, setCreating] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const moved = useRef(false)

  // Focus comes back to New board when the form closes without a board.
  useEffect(() => {
    if (!creating && moved.current) trigger.current?.focus()
    moved.current = true
  }, [creating])

  const newBoard = (
    <button
      ref={trigger}
      type="button"
      className="button button-primary"
      onClick={() => {
        setCreating(true)
      }}
    >
      New board
    </button>
  )

  return (
    <div className="column">
      <div className="page-head">
        <h1>Boards</h1>
        {!creating && state.status === 'ready' && state.items.length > 0 && newBoard}
      </div>

      {creating && (
        <NewBoardForm
          onCreated={(board) => {
            void navigate(boardPath(board.id))
          }}
          onCancel={() => {
            setCreating(false)
          }}
        />
      )}

      {state.status === 'loading' && (
        <p className="status status-fill" role="status">
          Loading…
        </p>
      )}
      {state.status === 'error' && (
        <EmptyState title="Your boards did not load">The server did not answer. Reload to try again.</EmptyState>
      )}

      {state.status === 'ready' && state.items.length === 0 && !state.next && !creating && (
        <EmptyState title="No boards yet" action={newBoard}>
          A board is a private group. Members make memes for each other, and nobody else can open them.
        </EmptyState>
      )}

      {state.items.length > 0 && (
        <ol className="board-list">
          {state.items.map((b) => (
            <li key={b.id}>
              <Link to={boardPath(b.id)} className="board-row">
                <span className="board-name">{b.name}</span>
                <span className="board-meta">
                  {memberCount(b.member_count)}
                  <span aria-hidden="true"> · </span>
                  <span className="visually-hidden">, </span>
                  {b.role === 'owner' ? 'Owner' : 'Member'}
                </span>
              </Link>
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
