import { useAuth0 } from '@auth0/auth0-react'
import { useId, useState } from 'react'
import { like, unlike } from '../api/funnies'
import type { LikeState } from '../api/funnies'
import { useSignIn } from '../auth/actions'
import { likeRefusal } from './likeWords'

function HeartIcon() {
  return (
    <svg className="like-heart" viewBox="0 0 24 24" width="18" height="18" aria-hidden="true" focusable="false">
      <path
        d="M12 20.5s-7.5-4.6-9.2-9.4C1.8 8 3.5 4.8 6.8 4.8c2 0 3.5 1.1 5.2 3.1 1.7-2 3.2-3.1 5.2-3.1 3.3 0 5 3.2 4 6.3-1.7 4.8-9.2 9.4-9.2 9.4Z"
        strokeWidth="1.8"
        strokeLinejoin="round"
      />
    </svg>
  )
}

const noun = (n: number): string => (n === 1 ? '1 like' : `${String(n)} likes`)

interface LikeButtonProps {
  id: string
  likes: number
  liked: boolean
  /** The caller's own meme: the count shows and there is nothing to press. */
  own?: boolean
}

/**
 * A heart with the count. Signed out it opens sign-in. The toggle shows its
 * result at once and goes back, with the reason, when the server refuses.
 * Parents key it on the server's numbers, so a refetch starts it afresh.
 */
export function LikeButton({ id, likes, liked, own = false }: LikeButtonProps) {
  const { isAuthenticated, isLoading } = useAuth0()
  const signIn = useSignIn()
  const [shown, setShown] = useState<LikeState>({ likes, liked })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const note = useId()
  if (own) {
    return (
      <span className="like like-static" role="img" aria-label={noun(likes)}>
        <HeartIcon />
        <span className="like-count" aria-hidden="true">
          {likes}
        </span>
      </span>
    )
  }

  async function toggle() {
    if (busy) return
    if (!isAuthenticated) {
      void signIn()
      return
    }
    const before = shown
    // Optimistic: the heart and count move now.
    setShown({ liked: !before.liked, likes: Math.max(0, before.likes + (before.liked ? -1 : 1)) })
    setBusy(true)
    setError(null)
    const out = await (before.liked ? unlike(id) : like(id))
    setBusy(false)
    if (out.ok) {
      setShown(out.data)
      return
    }
    setShown(before)
    setError(likeRefusal(out.problem))
  }

  return (
    <span className="like-wrap">
      <button
        type="button"
        className="like"
        aria-pressed={shown.liked}
        aria-label={`Like, ${noun(shown.likes)}`}
        aria-describedby={error ? note : undefined}
        aria-busy={busy || undefined}
        disabled={isLoading}
        onClick={() => {
          void toggle()
        }}
      >
        <HeartIcon />
        <span className="like-count" aria-hidden="true">
          {shown.likes}
        </span>
      </button>
      <span id={note} className="like-note form-error" role="status">
        {error}
      </span>
    </span>
  )
}
