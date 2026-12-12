import { useAuth0 } from '@auth0/auth0-react'
import { useRef, useState } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import { boardPath } from '../api/boards'
import { COLUMN_SIZES, canShowImage, imageFallback, imageSrcSet, isSignedImage, memeBoard } from '../api/saved'
import type { MemeDetail } from '../api/saved'
import { creditLine } from '../api/sources'
import { useMeme } from '../api/useMeme'
import { EmptyState } from '../shell/EmptyState'
import { LikeButton } from '../shell/LikeButton'
import { usePageTitle } from '../shell/usePageTitle'
import { useSignedImages } from '../shell/useSignedImages'
import { DeleteMeme } from './meme/DeleteMeme'
import { ReportForm } from './meme/ReportForm'
import { ModerationNotice } from './meme/ModerationNotice'
import { ShareSheet } from './meme/ShareSheet'
import { SubmitToFunnies } from './meme/SubmitToFunnies'
import { NotFound } from './NotFound'

const noop = () => undefined

function openedByASave(state: unknown): boolean {
  return typeof state === 'object' && state !== null && 'share' in state && state.share === true
}

export function Meme() {
  const { id = '' } = useParams()
  const { isLoading, isAuthenticated } = useAuth0()
  const { meme, refetch } = useMeme(id, !isLoading, isAuthenticated)
  usePageTitle(meme.status === 'ready' ? titleOf(meme.meme) : 'Meme')
  if (meme.status === 'missing') return <NotFound />
  if (meme.status === 'error') {
    return <EmptyState title="The meme did not load">The server did not answer. Reload to try again.</EmptyState>
  }
  if (meme.status === 'loading') {
    return (
      <p className="status status-fill" role="status">
        Loading meme…
      </p>
    )
  }
  return <Loaded key={id} meme={meme.meme} refetch={refetch} />
}

function titleOf(m: MemeDetail): string {
  return m.author.handle ? `Meme by @${m.author.handle}` : 'Meme'
}

const HIDDEN_REASONS: Record<string, string> = {
  reports: 'Other people reported it. It stays hidden until a moderator looks at it.',
}

const WITHDRAWN = 'The panel this meme was made from is no longer available.'

function statusNote(m: MemeDetail): string | null {
  if (m.status === 'published') return m.available ? null : WITHDRAWN
  const reason = m.hidden_reason ? (HIDDEN_REASONS[m.hidden_reason] ?? m.hidden_reason) : null
  const head = m.status === 'hidden' ? 'Hidden.' : 'Removed.'
  return reason ? `${head} ${reason}` : head
}

function Loaded({ meme, refetch }: { meme: MemeDetail; refetch: () => Promise<string | null> }) {
  const { isAuthenticated } = useAuth0()
  const navigate = useNavigate()
  const location = useLocation()
  // A save sends people here with the sheet open; anyone else finds it closed.
  const [openedBySave] = useState(() => openedByASave(location.state))
  const [sheet, setSheet] = useState(openedBySave)
  const [reporting, setReporting] = useState(false)
  // Why the decision on screen changed under the author, kept across the refetch that replaces it.
  const [moderationNote, setModerationNote] = useState<string | null>(null)
  const reportTrigger = useRef<HTMLButtonElement>(null)
  const board = memeBoard(meme)
  // A signed image URL (a board meme's, or a hidden or removed meme's for its author) runs out: ask for fresh ones
  // after a long absence or a failed image.
  const signed = isSignedImage(meme.image)
  const onImageError = useSignedImages(
    signed
      ? () => {
          void refetch()
        }
      : noop,
  )

  // Anyone can open the link and image only while the meme is available: published, from a panel still approved.
  const visible = meme.available
  const note = meme.mine ? statusNote(meme) : null
  const canReport = isAuthenticated && !meme.mine && visible
  // Funnies memes can be liked; the author sees the count and no button.
  const inFunnies = visible && meme.featured
  // The author of a published link meme can ask for Funnies; a board meme never can.
  const canSubmit = meme.mine && visible && board === null
  const remixPath = `/make/${meme.source.id}?from=${meme.id}`

  return (
    <div className="column">
      <div className="page-head">
        <h1>{titleOf(meme)}</h1>
        <div className="page-actions">
          {inFunnies && (
            <LikeButton
              key={`${meme.id}:${String(meme.likes)}:${String(meme.liked)}`}
              id={meme.id}
              likes={meme.likes}
              liked={meme.liked}
              own={meme.mine}
            />
          )}
          {visible && (
            <button
              type="button"
              className={meme.mine && !sheet ? 'button button-primary' : 'button'}
              aria-expanded={sheet}
              onClick={() => {
                setSheet(!sheet)
              }}
            >
              Share
            </button>
          )}
          {visible && (
            <Link to={remixPath} className={!meme.mine && !sheet ? 'button button-primary' : 'button'}>
              Remix
            </Link>
          )}
        </div>
      </div>

      {board && (
        <p className="board-link">
          In <Link to={boardPath(board.id)}>{board.name}</Link>
        </p>
      )}

      {meme.moderation ? (
        <ModerationNotice
          key={`${meme.id}:${meme.moderation.action_id}:${meme.moderation.appeal?.status ?? 'none'}`}
          memeId={meme.id}
          moderation={meme.moderation}
          notice={moderationNote}
          onStale={(line) => {
            setModerationNote(line ?? null)
            void refetch()
          }}
        />
      ) : (
        note && (
          <p className="notice-block" role="status">
            {note}
          </p>
        )
      )}

      {sheet && visible && <ShareSheet id={meme.id} image={meme.image} focusOnOpen={openedBySave} board={board} refreshImage={refetch} />}

      {canShowImage(meme) && (
        <img
          className="feed-image meme-image"
          src={imageFallback(meme.image)}
          srcSet={imageSrcSet(meme.image, meme.width)}
          sizes={COLUMN_SIZES}
          alt={altOf(meme)}
          width={meme.width}
          height={meme.height}
          loading="eager"
          decoding="async"
          fetchPriority="high"
          onError={signed ? onImageError : undefined}
        />
      )}
      <p className="credit">
        {creditLine(meme.source)}. {meme.source.title}.{' '}
        {meme.source.source_url && (
          <a href={meme.source.source_url} target="_blank" rel="noreferrer">
            Source
          </a>
        )}
        {meme.parent_id && (
          <>
            {' '}
            <Link to={`/m/${meme.parent_id}`}>Original meme</Link>
          </>
        )}
      </p>

      {(meme.mine || canReport) && (
        <div className="meme-tools">
          {canSubmit && (
            <SubmitToFunnies
              key={`${meme.id}:${meme.submission?.status ?? 'none'}:${String(meme.featured)}`}
              id={meme.id}
              featured={meme.featured}
              submission={meme.submission}
              onStale={() => {
                void refetch()
              }}
            />
          )}
          {meme.mine && (
            <DeleteMeme
              id={meme.id}
              onDeleted={() => {
                void navigate('/account/memes', { replace: true })
              }}
            />
          )}
          {canReport &&
            (reporting ? (
              <ReportForm
                id={meme.id}
                onClose={() => {
                  setReporting(false)
                  // The trigger is back after this render; focus it then.
                  requestAnimationFrame(() => reportTrigger.current?.focus())
                }}
              />
            ) : (
              <button
                ref={reportTrigger}
                type="button"
                className="button"
                onClick={() => {
                  setReporting(true)
                }}
              >
                Report
              </button>
            ))}
        </div>
      )}
    </div>
  )
}

/** The lines on the meme, as the description of its image. */
function altOf(m: MemeDetail): string {
  const lines = [...(m.content.areas ?? []).map((a) => a.text), ...(m.content.added ?? []).map((b) => b.text)].map((t) => t.trim()).filter((t) => t !== '')
  return lines.length > 0 ? `${m.source.title}: ${lines.join(' / ')}` : m.source.title
}
