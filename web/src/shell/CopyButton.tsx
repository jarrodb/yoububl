import { useEffect, useRef, useState } from 'react'
import type { RefObject } from 'react'

interface CopyButtonProps {
  text: string
  label?: string
  /** Where focus and selection go when the clipboard refuses, so the text can be copied by hand. */
  fallback?: RefObject<HTMLInputElement | null>
  primary?: boolean
}

/** Copies text; says "Copied" for a moment, or says how to copy by hand. */
export function CopyButton({ text, label = 'Copy link', fallback, primary = false }: CopyButtonProps) {
  const [state, setState] = useState<'idle' | 'copied' | 'manual'>('idle')
  const alive = useRef(true)
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])
  useEffect(() => {
    if (state !== 'copied') return
    const timer = setTimeout(() => {
      setState('idle')
    }, 2500)
    return () => {
      clearTimeout(timer)
    }
  }, [state])

  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      if (alive.current) setState('copied')
    } catch {
      fallback?.current?.focus()
      fallback?.current?.select()
      if (alive.current) setState('manual')
    }
  }

  return (
    <>
      <button
        type="button"
        className={primary ? 'button button-primary' : 'button'}
        onClick={() => {
          void copy()
        }}
      >
        {state === 'copied' ? 'Copied' : label}
      </button>
      <span className="visually-hidden" role="status">
        {state === 'copied' ? 'Link copied.' : state === 'manual' ? 'Copying did not work. Copy it by hand.' : ''}
      </span>
      {state === 'manual' && <span className="field-note">Copying did not work. The link is selected: copy it by hand.</span>}
    </>
  )
}
