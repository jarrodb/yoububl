import type { PlacedBubble } from './added'

// The builder's unsaved work, kept in sessionStorage across the sign-in
// redirect. One draft per panel. It is not removed on read: a new account is
// sent to pick a handle and back, so the builder mounts more than once on
// the way. It goes when the meme saves, when the person edits it, or after
// MAX_AGE_MS.

/** A draft older than this is ignored. */
export const MAX_AGE_MS = 30 * 60 * 1000

export interface Draft {
  texts: string[]
  added: PlacedBubble[]
  parentId: string | null
  /** The ?from the builder was opened with; a draft is restored only to the same one. */
  from: string | null
  /** The ?board the builder was opened with, so a draft is restored only to the same entry point. */
  entry: string | null
  /** The board it was being saved to, which the person may have changed since; null for a link. */
  board: string | null
  /** The board came from a remix of a board meme and cannot change. */
  boardLocked: boolean
}

const PREFIX = 'yoububl:draft:'

const keyFor = (sourceId: string): string => `${PREFIX}${sourceId}`

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null
}

function isNumberTuple(v: unknown, n: number): v is number[] {
  return Array.isArray(v) && v.length === n && v.every((x) => typeof x === 'number' && Number.isFinite(x))
}

function isBubble(v: unknown): v is PlacedBubble {
  if (!isObject(v)) return false
  return (
    typeof v.id === 'number' &&
    (v.kind === 'oval' || v.kind === 'box') &&
    (v.style === 'balloon' || v.style === 'blend') &&
    isNumberTuple(v.box, 4) &&
    (v.tail === null || isNumberTuple(v.tail, 2)) &&
    typeof v.text === 'string'
  )
}

/** Parses stored text into a draft, or null when it is not one or is too old. */
export function parseDraft(raw: string | null, now: number = Date.now()): Draft | null {
  if (raw === null) return null
  let value: unknown
  try {
    value = JSON.parse(raw)
  } catch {
    return null
  }
  if (!isObject(value)) return null
  const { texts, added, parentId, from, entry, board, boardLocked, at } = value
  if (typeof at !== 'number' || now - at > MAX_AGE_MS || now < at) return null
  if (!Array.isArray(texts) || !texts.every((t) => typeof t === 'string')) return null
  if (!Array.isArray(added) || !added.every(isBubble)) return null
  if (parentId !== null && typeof parentId !== 'string') return null
  if (from !== null && typeof from !== 'string') return null
  if (entry !== null && typeof entry !== 'string') return null
  if (board !== null && typeof board !== 'string') return null
  if (typeof boardLocked !== 'boolean') return null
  return { texts, added, parentId, from, entry, board, boardLocked }
}

/** Keeps the draft for the page that comes back from sign-in. False when storage is blocked. */
export function stashDraft(sourceId: string, draft: Draft): boolean {
  try {
    sessionStorage.setItem(keyFor(sourceId), JSON.stringify({ ...draft, at: Date.now() }))
    return true
  } catch {
    return false
  }
}

/**
 * The stored draft for a panel opened with this `from` and `?board`, left in
 * place. A draft made while remixing one meme is not offered when another is
 * opened, and one made on the plain panel is not offered when the panel is
 * opened from a board's Make, which would override the board.
 */
export function peekDraft(sourceId: string, from: string | null, entry: string | null): Draft | null {
  try {
    const draft = parseDraft(sessionStorage.getItem(keyFor(sourceId)))
    return draft?.from === from && draft.entry === entry ? draft : null
  } catch {
    return null
  }
}

/**
 * Removes the panel's draft when it was made with this `from` and `?board`. A
 * draft kept for another remix of the panel, another entry point, or the
 * blank panel, stays.
 */
export function clearDraft(sourceId: string, from: string | null, entry: string | null): void {
  try {
    const raw = sessionStorage.getItem(keyFor(sourceId))
    if (raw === null) return
    const draft = parseDraft(raw)
    if (draft === null || (draft.from === from && draft.entry === entry)) sessionStorage.removeItem(keyFor(sourceId))
  } catch {
    // Storage blocked: nothing was kept.
  }
}
