import { useAuth0 } from '@auth0/auth0-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { pageLoadSeed, reseed, useMemes } from '../api/memes'
import { COLUMN_SIZES, imageFallback, imageSrcSet, memePath } from '../api/saved'
import type { MemeOrder } from '../api/memes'
import { creditLine, useSources } from '../api/sources'
import { EmptyState } from '../shell/EmptyState'
import { LikeButton } from '../shell/LikeButton'
import { useLoadMore } from '../shell/useLoadMore'
import { usePageTitle } from '../shell/usePageTitle'

const orders: { value: MemeOrder; label: string }[] = [
  { value: 'mix', label: 'Mix' },
  { value: 'new', label: 'New' },
  { value: 'top', label: 'Top' },
]

export function Funnies() {
  usePageTitle('Funnies')
  const [order, setOrder] = useState<MemeOrder>('mix')
  const [seed, setSeed] = useState(pageLoadSeed)
  const { isLoading, isAuthenticated } = useAuth0()
  // The heading and order controls stay mounted; only the list resets, so a
  // keyboard user switching Mix and New keeps focus on the radio group.
  return (
    <div className="column">
      <div className="page-head">
        <h1>Funnies</h1>
        <div className="page-actions funnies-actions">
          <div className="segmented" role="radiogroup" aria-label="Order">
            {orders.map((o) => (
              <label key={o.value}>
                <input
                  type="radio"
                  name="order"
                  value={o.value}
                  checked={order === o.value}
                  onChange={() => {
                    setOrder(o.value)
                  }}
                />
                <span>{o.label}</span>
              </label>
            ))}
          </div>
          {/* Floats in the corner on wide screens; on a phone it sits here, off the panels. */}
          {order === 'mix' && (
            <ShuffleButton
              onShuffle={() => {
                setSeed(reseed())
                window.scrollTo({ top: 0 })
              }}
            />
          )}
          <Link to="/make" className="button button-primary">
            Make one
          </Link>
        </div>
      </div>

      {/* Each meme says whether the caller likes it, so the list waits for sign-in and starts again when it changes. */}
      {isLoading ? (
        <p className="status status-fill" role="status">
          Loading…
        </p>
      ) : (
        <MemeList key={`${order}-${String(seed)}-${String(isAuthenticated)}`} order={order} seed={seed} />
      )}
    </div>
  )
}

function ShuffleIcon() {
  return (
    <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
      <path
        d="M16 3h5v5M4 20 21 3M21 16v5h-5M15 15l6 6M4 4l5 5"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  )
}

const HIDE_SHUFFLE_KEY = 'yoububl.shuffle.hidden'

function shuffleHidden(): boolean {
  try {
    return localStorage.getItem(HIDE_SHUFFLE_KEY) === '1'
  } catch {
    return false
  }
}

/**
 * Reshuffles Mix. On wide screens a quiet floating button, faint until hovered
 * or focused, whose x hides it for good on this device. On a phone an icon
 * button beside the order controls, which the x does not hide (app.css).
 */
function ShuffleButton({ onShuffle }: { onShuffle: () => void }) {
  const [hidden, setHidden] = useState(shuffleHidden)
  return (
    <div className="shuffle" data-hidden={hidden || undefined}>
      <button type="button" className="shuffle-go" aria-label="Shuffle" onClick={onShuffle}>
        <ShuffleIcon />
        <span className="shuffle-label">Shuffle</span>
      </button>
      <button
        type="button"
        className="shuffle-hide"
        aria-label="Hide the shuffle button"
        onClick={() => {
          try {
            localStorage.setItem(HIDE_SHUFFLE_KEY, '1')
          } catch {
            // Storage blocked: hidden until the next load.
          }
          setHidden(true)
        }}
      >
        ×
      </button>
    </div>
  )
}

function MemeList({ order, seed }: { order: MemeOrder; seed: number }) {
  const { state, more } = useMemes(order, seed)
  const sentinel = useLoadMore<HTMLDivElement>(
    state.status === 'ready' && state.next !== null && !state.loadingMore,
    more,
  )

  return (
    <>
      {state.status === 'loading' && <p className="status status-fill">Loading…</p>}

      {state.status === 'error' && (
        <EmptyState title="Funnies did not load">The server did not answer. Reload to try again.</EmptyState>
      )}

      {/* No memes yet: the panels waiting for one stand in. */}
      {state.status === 'ready' && state.items.length === 0 && <PanelFeed />}

      {state.items.length > 0 && (
        <ol className="feed">
          {state.items.map((m, i) => (
            <li key={m.id} className="feed-item">
              <Link to={memePath(m.id)} className="feed-panel" aria-label={`Open meme from ${m.source.title}`}>
                <img
                  className="feed-image"
                  src={imageFallback(m.image)}
                  srcSet={imageSrcSet(m.image, m.width)}
                  sizes={COLUMN_SIZES}
                  alt=""
                  width={m.width}
                  height={m.height}
                  loading={i === 0 ? 'eager' : 'lazy'}
                  fetchPriority={i === 0 ? 'high' : undefined}
                  decoding="async"
                />
              </Link>
              <div className="feed-meta">
                <span className="feed-lead">
                  <LikeButton key={`${m.id}:${String(m.likes)}:${String(m.liked)}`} id={m.id} likes={m.likes} liked={m.liked} own={m.mine} />
                  <span className="feed-credit">{creditLine(m.source)}</span>
                </span>
                <Link to={`/make/${m.source.id}`} className="button button-soft">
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
    </>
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
