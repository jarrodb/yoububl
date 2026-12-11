import { useAuth0 } from '@auth0/auth0-react'
import { useId, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { removeBoard, removeMember } from '../api/boards'
import type { Board as BoardInfo } from '../api/boards'
import { useBoard } from '../api/useBoards'
import { useMe } from '../auth/me-context'
import { EmptyState } from '../shell/EmptyState'
import { usePageTitle } from '../shell/usePageTitle'
import { BoardMemes } from './board/BoardMemes'
import { Confirm } from './board/Confirm'
import { Invites } from './board/Invites'
import { memberCount } from './board/format'
import { Members } from './board/Members'
import { NotFound } from './NotFound'

export function Board() {
  const { id = '' } = useParams()
  const { isLoading, isAuthenticated } = useAuth0()
  const { board, refetch } = useBoard(id, !isLoading, isAuthenticated)
  usePageTitle(board.status === 'ready' ? board.board.name : 'Board')
  if (board.status === 'missing') return <NotFound />
  if (board.status === 'error') {
    return <EmptyState title="The board did not load">The server did not answer. Reload to try again.</EmptyState>
  }
  if (board.status === 'loading') {
    return (
      <p className="status status-fill" role="status">
        Loading board…
      </p>
    )
  }
  return <Loaded key={id} board={board.board} refetch={refetch} />
}

function Loaded({ board, refetch }: { board: BoardInfo; refetch: () => void }) {
  const [panel, setPanel] = useState(false)
  const navigate = useNavigate()
  const { me } = useMe()
  const owner = board.role === 'owner'
  const panelId = useId()

  return (
    <div>
      <div className="page-head">
        <div>
          <h1>{board.name}</h1>
          <p className="page-note">
            {memberCount(board.member_count)}
            <span aria-hidden="true"> · </span>
            <span className="visually-hidden">, </span>
            {owner ? 'You own this board' : `Owned by @${board.owner.handle ?? 'unknown'}`}
          </p>
        </div>
        <div className="page-actions">
          <button
            type="button"
            className="button"
            aria-expanded={panel}
            aria-controls={panel ? panelId : undefined}
            onClick={() => {
              setPanel(!panel)
            }}
          >
            {owner ? 'Manage' : 'Members'}
          </button>
          <Link to={`/make?board=${board.id}`} className="button button-primary">
            Make a meme
          </Link>
        </div>
      </div>

      {panel && (
        <div id={panelId} className="board-panel">
          {owner && <Invites boardId={board.id} />}
          <Members boardId={board.id} boardName={board.name} owner={owner} onRemoved={refetch} />
          <section className="board-section">
            <h2>{owner ? 'Delete board' : 'Leave board'}</h2>
            {owner ? (
              <>
                <p className="page-note">Deletes the board with all its memes, its members and its links. This cannot be undone.</p>
                <Confirm
                  label="Delete board"
                  question={
                    <>
                      Delete {board.name}? Its memes, members and invite links are deleted for good.
                    </>
                  }
                  confirmLabel="Delete board"
                  busyLabel="Deleting"
                  run={() => removeBoard(board.id)}
                  onDone={() => {
                    void navigate('/boards', { replace: true })
                  }}
                />
              </>
            ) : (
              <>
                <p className="page-note">You will no longer open this board or the memes in it, including your own. They stay in the board.</p>
                {me?.handle ? (
                  <Confirm
                    label="Leave board"
                    question={<>Leave {board.name}? You can join again only with a new invite link.</>}
                    confirmLabel="Leave board"
                    busyLabel="Leaving"
                    run={() => removeMember(board.id, me.handle ?? '')}
                    onDone={() => {
                      void navigate('/boards', { replace: true })
                    }}
                  />
                ) : null}
              </>
            )}
          </section>
        </div>
      )}

      <BoardMemes boardId={board.id} />
    </div>
  )
}
