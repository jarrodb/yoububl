import { MAX_ADDED } from '../../render/protocol'
import type { AddedBubble } from '../../render/protocol'

// State and rules for the bubbles a meme adds over a panel. Pure: the page
// feeds it pointer and keyboard intents, the renderer gets toRenderer().
// All geometry is normalized to the image, as the renderer expects.

export type Box = [number, number, number, number]
export type Point = [number, number]
export type Corner = 'nw' | 'ne' | 'sw' | 'se'
export type Kind = AddedBubble['kind']
export type Style = AddedBubble['style']
export type Preset = 'balloon' | 'box' | 'cover'

export interface PlacedBubble {
  id: number
  kind: Kind
  style: Style
  box: Box
  /** Tail tip. Only a balloon has one. */
  tail: Point | null
  text: string
}

export interface AddedState {
  /** Image size in pixels, for the minimum side. */
  w: number
  h: number
  nextId: number
  selected: number | null
  bubbles: PlacedBubble[]
}

/** The renderer refuses a side under 4% of the shorter side; stay clear of it. */
const MIN_SHARE = 0.05
const DEFAULT_W = 0.35
const DEFAULT_H = 0.18
/** Each bubble already on the panel moves the next one over by this much. */
const STAGGER = 0.03
const STAGGER_STEPS = 6
// Where new bubbles go, as the top left corner, tried in turn: the first that
// overlaps no earlier bubble wins, so a second bubble does not hide the first.
const SPOTS: Point[] = [
  [0.5 - DEFAULT_W / 2, 0.5 - DEFAULT_H / 2],
  [0.06, 0.06],
  [0.94 - DEFAULT_W, 0.06],
  [0.06, 0.94 - DEFAULT_H],
  [0.94 - DEFAULT_W, 0.94 - DEFAULT_H],
  [0.5 - DEFAULT_W / 2, 0.06],
]

function overlaps(a: Box, b: Box): boolean {
  return a[0] < b[2] && b[0] < a[2] && a[1] < b[3] && b[1] < a[3]
}

export function initAdded(size: { w: number; h: number }): AddedState {
  return { w: size.w, h: size.h, nextId: 1, selected: null, bubbles: [] }
}

export const clamp = (v: number, lo: number, hi: number): number => Math.min(Math.max(v, lo), hi)

/** The smallest width and height, normalized. */
export function minSize(w: number, h: number): [number, number] {
  const short = Math.min(w, h)
  return [(MIN_SHARE * short) / w, (MIN_SHARE * short) / h]
}

/** A tail tip below and left of the box's center, or above it when there is no room below. */
export function defaultTail(box: Box): Point {
  const bw = box[2] - box[0]
  const bh = box[3] - box[1]
  const x = box[0] + bw * 0.3
  const below = box[3] + bh * 0.35
  const y = below <= 1 ? below : box[1] - bh * 0.35
  return [clamp(x, 0, 1), clamp(y, 0, 1)]
}

function placeNew(state: AddedState, preset: Preset): PlacedBubble {
  const at = (x: number, y: number): Box => {
    const x0 = clamp(x, 0, 1 - DEFAULT_W)
    const y0 = clamp(y, 0, 1 - DEFAULT_H)
    return [x0, y0, x0 + DEFAULT_W, y0 + DEFAULT_H]
  }
  const free = SPOTS.map(([x, y]) => at(x, y)).find((c) => state.bubbles.every((b) => !overlaps(c, b.box)))
  // Every spot taken: stagger from the center.
  const offset = (state.bubbles.length % STAGGER_STEPS) * STAGGER
  const [cx, cy] = SPOTS[0] ?? [0, 0]
  const box: Box = free ?? at(cx + offset, cy + offset)
  const balloon = preset === 'balloon'
  return {
    id: state.nextId,
    kind: balloon ? 'oval' : 'box',
    style: preset === 'cover' ? 'blend' : 'balloon',
    box,
    tail: balloon ? defaultTail(box) : null,
    text: '',
  }
}

export type AddedAction =
  | { type: 'add'; preset: Preset }
  | { type: 'select'; id: number | null }
  /** from is the bubble when the drag began; the tail is placed from it, so dragging back undoes any clamping. */
  | { type: 'moveTo'; id: number; x: number; y: number; from?: Pick<PlacedBubble, 'box' | 'tail'> }
  | { type: 'resize'; id: number; corner: Corner; to: Point }
  | { type: 'moveTail'; id: number; to: Point }
  | { type: 'setKind'; id: number; kind: Kind }
  | { type: 'setStyle'; id: number; style: Style }
  | { type: 'toggleTail'; id: number }
  | { type: 'setText'; id: number; text: string }
  | { type: 'remove'; id: number }

function update(state: AddedState, id: number, change: (b: PlacedBubble) => PlacedBubble): AddedState {
  const at = state.bubbles.findIndex((b) => b.id === id)
  const cur = state.bubbles[at]
  if (!cur) return state
  const next = change(cur)
  if (next === cur) return state
  return { ...state, bubbles: state.bubbles.map((b, i) => (i === at ? next : b)) }
}

function moveTo(b: PlacedBubble, x: number, y: number, from: Pick<PlacedBubble, 'box' | 'tail'> = b): PlacedBubble {
  const bw = b.box[2] - b.box[0]
  const bh = b.box[3] - b.box[1]
  const x0 = clamp(x, 0, 1 - bw)
  const y0 = clamp(y, 0, 1 - bh)
  if (x0 === b.box[0] && y0 === b.box[1]) return b
  // The tail rides along by what the body moved since from, clamped to the
  // image; measured from the start of the drag, so it regains its length when
  // the body comes back.
  const dx = x0 - from.box[0]
  const dy = y0 - from.box[1]
  const tail: Point | null = from.tail && [clamp(from.tail[0] + dx, 0, 1), clamp(from.tail[1] + dy, 0, 1)]
  return { ...b, box: [x0, y0, x0 + bw, y0 + bh], tail }
}

function resize(b: PlacedBubble, corner: Corner, to: Point, w: number, h: number): PlacedBubble {
  const [minW, minH] = minSize(w, h)
  let [x0, y0, x1, y1] = b.box
  // The corner opposite the dragged one stays where it is.
  if (corner === 'nw' || corner === 'sw') x0 = clamp(to[0], 0, x1 - minW)
  else x1 = clamp(to[0], x0 + minW, 1)
  if (corner === 'nw' || corner === 'ne') y0 = clamp(to[1], 0, y1 - minH)
  else y1 = clamp(to[1], y0 + minH, 1)
  if (x0 === b.box[0] && y0 === b.box[1] && x1 === b.box[2] && y1 === b.box[3]) return b
  return { ...b, box: [x0, y0, x1, y1] }
}

export function addedReducer(state: AddedState, action: AddedAction): AddedState {
  switch (action.type) {
    case 'add': {
      if (state.bubbles.length >= MAX_ADDED) return state
      const bubble = placeNew(state, action.preset)
      return { ...state, nextId: state.nextId + 1, selected: bubble.id, bubbles: [...state.bubbles, bubble] }
    }
    case 'select': {
      const id = action.id !== null && state.bubbles.some((b) => b.id === action.id) ? action.id : null
      return id === state.selected ? state : { ...state, selected: id }
    }
    case 'moveTo':
      return update(state, action.id, (b) => moveTo(b, action.x, action.y, action.from))
    case 'resize':
      return update(state, action.id, (b) => resize(b, action.corner, action.to, state.w, state.h))
    case 'moveTail':
      return update(state, action.id, (b) => {
        if (b.style !== 'balloon' || !b.tail) return b
        const tail: Point = [clamp(action.to[0], 0, 1), clamp(action.to[1], 0, 1)]
        return tail[0] === b.tail[0] && tail[1] === b.tail[1] ? b : { ...b, tail }
      })
    case 'setKind':
      return update(state, action.id, (b) => (b.kind === action.kind ? b : { ...b, kind: action.kind }))
    case 'setStyle':
      // Blend draws no tail, so it drops it. Balloon does not bring one back;
      // the tail switch does.
      return update(state, action.id, (b) => {
        if (b.style === action.style) return b
        return { ...b, style: action.style, tail: action.style === 'blend' ? null : b.tail }
      })
    case 'toggleTail':
      return update(state, action.id, (b) => {
        if (b.style !== 'balloon') return b
        return { ...b, tail: b.tail ? null : defaultTail(b.box) }
      })
    case 'setText':
      return update(state, action.id, (b) => (b.text === action.text ? b : { ...b, text: action.text }))
    case 'remove': {
      if (!state.bubbles.some((b) => b.id === action.id)) return state
      return {
        ...state,
        selected: state.selected === action.id ? null : state.selected,
        bubbles: state.bubbles.filter((b) => b.id !== action.id),
      }
    }
  }
}

/** What the renderer is sent. The tail is sent for balloons only; values are held inside [0, 1]. */
export function toRenderer(bubbles: PlacedBubble[]): AddedBubble[] {
  return bubbles.map((b) => {
    const out: AddedBubble = {
      kind: b.kind,
      style: b.style,
      box: [clamp(b.box[0], 0, 1), clamp(b.box[1], 0, 1), clamp(b.box[2], 0, 1), clamp(b.box[3], 0, 1)],
      text: b.text,
    }
    if (b.style === 'balloon' && b.tail) out.tail = [clamp(b.tail[0], 0, 1), clamp(b.tail[1], 0, 1)]
    return out
  })
}

/** Maps a pointer position to image coordinates; null when the rectangle has no size. */
export function toNormalized(
  clientX: number,
  clientY: number,
  rect: { left: number; top: number; width: number; height: number },
): Point | null {
  if (rect.width <= 0 || rect.height <= 0) return null
  return [(clientX - rect.left) / rect.width, (clientY - rect.top) / rect.height]
}

/** The state with these bubbles already placed, as a restored draft or a remix has them. */
export function withBubbles(state: AddedState, bubbles: PlacedBubble[]): AddedState {
  const kept = bubbles.slice(0, MAX_ADDED)
  const nextId = kept.reduce((top, b) => Math.max(top, b.id), 0) + 1
  return { ...state, nextId, selected: null, bubbles: kept }
}
