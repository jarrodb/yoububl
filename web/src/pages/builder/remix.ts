import { useAuth0 } from '@auth0/auth0-react'
import { useEffect, useState } from 'react'
import { fetchMeme } from '../../api/saved'
import { memeBoard } from '../../api/saved'
import type { MemeDetail } from '../../api/saved'
import type { SourceView } from '../../api/sources'
import type { PlacedBubble } from './added'
import { peekDraft } from './draft'

/** What the builder starts with: texts and added bubbles, and the meme they remix. */
export interface Seed {
  texts: string[]
  added: PlacedBubble[]
  parentId: string | null
  /** The board to save to. Undefined: no opinion, so ?board= applies. */
  board?: string | null
  /** A remix of a board meme saves to its board and cannot change it. */
  boardLocked?: boolean
}

/** A saved meme's content laid out on a panel's areas, in the panel's order. */
export function seedFromMeme(meme: MemeDetail, source: SourceView): Seed {
  const byArea = new Map((meme.content.areas ?? []).map((a) => [a.area_id, a.text]))
  return {
    texts: (source.areas ?? []).map((a) => byArea.get(a.id) ?? ''),
    added: (meme.content.added ?? []).flatMap((b) => (b.box ? [{ ...b, box: b.box }] : [])).map((b, i) => ({
      id: i + 1,
      kind: b.kind,
      style: b.style,
      box: b.box,
      tail: b.tail ?? null,
      text: b.text,
    })),
    parentId: meme.id,
    board: memeBoard(meme)?.id,
    boardLocked: memeBoard(meme) !== null,
  }
}

export type SeedState =
  | { status: 'loading' }
  | { status: 'ready'; seed: Seed | null; notice: string | null }

const GONE = 'That meme is not available, so this starts from the blank panel.'

/**
 * The builder's starting point. A draft kept across sign-in wins; else the
 * meme named by ?from, which must be made from this panel; else a blank panel.
 */
export function useSeed(source: SourceView, from: string | null, entry: string | null): SeedState {
  const [draft] = useState(() => peekDraft(source.id, from, entry))
  const { isLoading, isAuthenticated } = useAuth0()
  // Keyed by what was asked, so a new id or session reads as loading without a reset in the effect.
  // The author alone can read a hidden meme, so the ask waits for sign-in to settle and repeats when it flips.
  const asked = `${from ?? ''}|${String(isAuthenticated)}`
  const [loaded, setLoaded] = useState<{ asked: string; value: SeedState } | null>(null)

  useEffect(() => {
    if (draft !== null || from === null || isLoading) return
    const abort = new AbortController()
    void fetchMeme(from, abort.signal).then((out) => {
      if (abort.signal.aborted) return
      const ready = (seed: Seed | null, notice: string | null): SeedState => ({ status: 'ready', seed, notice })
      let value: SeedState
      if (!out.ok) value = ready(null, GONE)
      else if (out.data.source.id !== source.id) value = ready(null, GONE)
      else value = ready(seedFromMeme(out.data, source), null)
      setLoaded({ asked, value })
    })
    return () => {
      abort.abort()
    }
  }, [draft, from, source, isLoading, asked])

  if (draft) return { status: 'ready', seed: draft, notice: null }
  if (from === null) return { status: 'ready', seed: null, notice: null }
  return loaded?.asked === asked ? loaded.value : { status: 'loading' }
}
