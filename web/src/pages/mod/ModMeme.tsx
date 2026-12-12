import { useState } from 'react'
import type { ReactNode } from 'react'
import { canShowImage, imageFallback, imageSrcSet, memeBoard } from '../../api/saved'
import type { MemeDetail } from '../../api/saved'
import { creditLine } from '../../api/sources'
import { formatWhen, memeLines } from './format'

function Thumb({ meme, onImageError }: { meme: MemeDetail; onImageError?: () => boolean }) {
  // A moderator's image URL is signed and runs out: the first failure asks for fresh ones through the queue, and a
  // second one (the image really is not served) leaves the box that says so. A new URL starts afresh (the key).
  const [failed, setFailed] = useState(false)
  if (failed || !canShowImage(meme)) {
    return (
      <span className="meme-gone" style={{ aspectRatio: `${String(meme.width)} / ${String(meme.height)}` }}>
        {meme.status === 'published' ? 'No image' : meme.status === 'hidden' ? 'Hidden' : 'Removed'}
      </span>
    )
  }
  return (
    <img
      src={imageFallback(meme.image)}
      srcSet={imageSrcSet(meme.image, meme.width)}
      sizes="(min-width: 640px) 224px, 256px"
      alt=""
      width={meme.width}
      height={meme.height}
      loading="lazy"
      decoding="async"
      onError={() => {
        if (!onImageError?.()) setFailed(true)
      }}
    />
  )
}

interface ModMemeProps {
  meme: MemeDetail
  /** Asks the queue for fresh signed image URLs; it answers once however many images fail. */
  onImageError?: () => boolean
  /** Context for this queue: who submitted it, what was reported, which action was appealed. */
  children?: ReactNode
  /** The actions, below the context. */
  actions?: ReactNode
}

/** A queue item: the meme's image and text, who made it, and where it stands, then the queue's own context and actions. */
export function ModMeme({ meme, onImageError, children, actions }: ModMemeProps) {
  const board = memeBoard(meme)
  const lines = memeLines(meme)
  return (
    <li className="queue-item" data-meme={meme.id}>
      <div className="queue-thumb">
        <Thumb key={meme.image} meme={meme} onImageError={onImageError} />
      </div>
      <div className="queue-body">
        <p className="queue-title">{lines.length > 0 ? lines.join(' / ') : 'No text'}</p>
        <p className="queue-facts">
          By {meme.author.handle ? `@${meme.author.handle}` : 'an account with no handle'}
          {' · '}
          {creditLine(meme.source)}
          {' · '}
          {meme.status}
          {board ? ` · in ${board.name}` : ''}
          {meme.featured ? ' · in Funnies' : ''}
          {' · '}
          {formatWhen(meme.created_at)}
        </p>
        {children}
        {actions && <div className="queue-actions">{actions}</div>}
      </div>
    </li>
  )
}
