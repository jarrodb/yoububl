import { useEffect, useId, useRef, useState } from 'react'
import { EXPIRY_MARGIN_MS, msUntilExpiry } from './expiry'

interface ShareSheetProps {
  id: string
  /** Path of the meme's PNG, for Download. */
  image: string
  /** Moves focus into the sheet when it mounts, for the page that opens it after a save. */
  focusOnOpen?: boolean
  /** Set for a board meme: its link opens only for the board's members, and the system share sheet is not offered. */
  board?: { name: string } | null
  /** Asks for the meme again and answers with its image path as it is now. A board meme's signed URL runs out. */
  refreshImage?: () => Promise<string | null>
}

/** Starts a download of a URL without a link on the page. */
function download(href: string, name: string) {
  const a = document.createElement('a')
  a.href = href
  a.download = name
  a.click()
}

type Notice = { kind: 'copied' } | { kind: 'manual' } | { kind: 'share-failed' } | null

const canShare = (): boolean => 'share' in navigator

/** The link and what to do with it: send it, copy it, or keep the file. */
export function ShareSheet({ id, image, focusOnOpen = false, board = null, refreshImage }: ShareSheetProps) {
  const url = `${window.location.origin}/m/${id}`
  const field = useId()
  const input = useRef<HTMLInputElement>(null)
  const first = useRef<HTMLButtonElement>(null)
  const [notice, setNotice] = useState<Notice>(null)

  useEffect(() => {
    if (focusOnOpen) first.current?.focus()
  }, [focusOnOpen])

  // "Copied" fades back to "Copy link" so a second copy reads as a new action.
  useEffect(() => {
    if (notice?.kind !== 'copied') return
    const timer = setTimeout(() => {
      setNotice(null)
    }, 2500)
    return () => {
      clearTimeout(timer)
    }
  }, [notice])

  async function copy() {
    try {
      await navigator.clipboard.writeText(url)
      setNotice({ kind: 'copied' })
    } catch {
      // No clipboard access: leave the link selected for a manual copy.
      input.current?.focus()
      input.current?.select()
      setNotice({ kind: 'manual' })
    }
  }

  async function share() {
    try {
      await navigator.share({ title: 'A meme on yoububl', url })
    } catch (err) {
      // Dismissing the system sheet is not a failure.
      if (!(err instanceof DOMException && err.name === 'AbortError')) setNotice({ kind: 'share-failed' })
    }
  }

  // A board meme's link is for members; handing it to an app's share sheet invites sending it to everyone.
  const sharing = canShare() && board === null
  const copied = notice?.kind === 'copied'
  return (
    <section className="sheet" aria-label="Share">
      <div className="field">
        <label htmlFor={field}>Link</label>
        <input
          ref={input}
          id={field}
          className="text-input"
          type="text"
          readOnly
          value={url}
          onFocus={(e) => {
            e.currentTarget.select()
          }}
        />
      </div>
      <div className="form-actions">
        {sharing && (
          <button
            ref={first}
            type="button"
            className="button button-primary"
            aria-label="Share with an app"
            onClick={() => {
              void share()
            }}
          >
            Share
          </button>
        )}
        <button
          ref={sharing ? undefined : first}
          type="button"
          className={sharing ? 'button' : 'button button-primary'}
          onClick={() => {
            void copy()
          }}
        >
          {copied ? 'Copied' : 'Copy link'}
        </button>
        <a
          className="button"
          href={image}
          download={`yoububl-${id}.png`}
          onClick={(e) => {
            // A board meme's URL is signed and expires. One that is out of time, or about to be, would answer 404:
            // fetch the meme again and download from the fresh URL instead.
            if (board === null || !refreshImage) return
            const left = msUntilExpiry(image)
            if (left !== null && left > EXPIRY_MARGIN_MS) return
            e.preventDefault()
            void refreshImage().then((fresh) => {
              download(fresh ?? image, `yoububl-${id}.png`)
            })
          }}
        >
          Download
        </a>
      </div>
      {board && <p className="field-note">Only members of {board.name} can open this link.</p>}
      <p className="field-note" role="status">
        {notice?.kind === 'copied' && 'Link copied.'}
        {notice?.kind === 'manual' && 'Copying did not work. The link is selected: copy it by hand.'}
        {notice?.kind === 'share-failed' && 'Sharing did not work. Copy the link instead.'}
      </p>
    </section>
  )
}
