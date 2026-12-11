import { useEffect, useId, useRef, useState } from 'react'

interface ShareSheetProps {
  id: string
  /** Path of the meme's PNG, for Download. */
  image: string
  /** Moves focus into the sheet when it mounts, for the page that opens it after a save. */
  focusOnOpen?: boolean
}

type Notice = { kind: 'copied' } | { kind: 'manual' } | { kind: 'share-failed' } | null

const canShare = (): boolean => 'share' in navigator

/** The link and what to do with it: send it, copy it, or keep the file. */
export function ShareSheet({ id, image, focusOnOpen = false }: ShareSheetProps) {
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

  const sharing = canShare()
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
        <a className="button" href={image} download={`yoububl-${id}.png`}>
          Download
        </a>
      </div>
      <p className="field-note" role="status">
        {notice?.kind === 'copied' && 'Link copied.'}
        {notice?.kind === 'manual' && 'Copying did not work. The link is selected: copy it by hand.'}
        {notice?.kind === 'share-failed' && 'Sharing did not work. Copy the link instead.'}
      </p>
    </section>
  )
}
