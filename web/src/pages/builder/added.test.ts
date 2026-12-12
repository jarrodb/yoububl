import { describe, expect, it } from 'vitest'
import { MAX_ADDED } from '../../render/protocol'
import { addedReducer, defaultTail, initAdded, minSize, toNormalized, toRenderer } from './added'
import type { AddedAction, AddedState, PlacedBubble, Preset } from './added'

function run(state: AddedState, ...actions: AddedAction[]): AddedState {
  return actions.reduce(addedReducer, state)
}

function withBubble(preset: Preset = 'balloon', size = { w: 640, h: 480 }): { state: AddedState; b: PlacedBubble } {
  const state = run(initAdded(size), { type: 'add', preset })
  const b = state.bubbles[0]
  if (!b) throw new Error('no bubble')
  return { state, b }
}

function only(state: AddedState): PlacedBubble {
  const b = state.bubbles[0]
  if (!b) throw new Error('no bubble')
  return b
}

describe('add', () => {
  it.each([
    ['balloon', 'oval', 'balloon', true],
    ['box', 'box', 'balloon', false],
    ['cover', 'box', 'blend', false],
  ] as const)('%s preset', (preset, kind, style, tail) => {
    const { state, b } = withBubble(preset)
    expect(b.kind).toBe(kind)
    expect(b.style).toBe(style)
    expect(b.tail !== null).toBe(tail)
    expect(state.selected).toBe(b.id)
    expect(b.text).toBe('')
  })

  it('is about 35% by 18% of the image, centered', () => {
    const { b } = withBubble('cover')
    expect(b.box[2] - b.box[0]).toBeCloseTo(0.35)
    expect(b.box[3] - b.box[1]).toBeCloseTo(0.18)
    expect((b.box[0] + b.box[2]) / 2).toBeCloseTo(0.5)
    expect((b.box[1] + b.box[3]) / 2).toBeCloseTo(0.5)
  })

  it('points the balloon tail down and left of center, outside the body', () => {
    const { b } = withBubble('balloon')
    const [tx, ty] = b.tail ?? [NaN, NaN]
    expect(tx).toBeLessThan(0.5)
    expect(ty).toBeGreaterThan(b.box[3])
  })

  it('places a new bubble where it overlaps no earlier one', () => {
    let state = withBubble('cover').state
    for (let i = 0; i < 4; i++) state = run(state, { type: 'add', preset: 'cover' })
    const boxes = state.bubbles.map((b) => b.box)
    for (let i = 0; i < boxes.length; i++) {
      for (let j = i + 1; j < boxes.length; j++) {
        const a = boxes[i]
        const b = boxes[j]
        if (!a || !b) continue
        const overlap = a[0] < b[2] && b[0] < a[2] && a[1] < b[3] && b[1] < a[3]
        expect(overlap, `bubbles ${i} and ${j}`).toBe(false)
      }
    }
    expect(state.selected).toBe(state.bubbles.at(-1)?.id)
  })

  it('keeps every staggered bubble inside the image', () => {
    let state = initAdded({ w: 640, h: 480 })
    for (let i = 0; i < MAX_ADDED; i++) state = run(state, { type: 'add', preset: 'balloon' })
    for (const b of state.bubbles) {
      for (const v of [...b.box, ...(b.tail ?? [])]) {
        expect(v).toBeGreaterThanOrEqual(0)
        expect(v).toBeLessThanOrEqual(1)
      }
    }
  })

  it('stops at the renderer limit', () => {
    let state = initAdded({ w: 640, h: 480 })
    for (let i = 0; i < MAX_ADDED + 3; i++) state = run(state, { type: 'add', preset: 'box' })
    expect(state.bubbles).toHaveLength(MAX_ADDED)
    expect(run(state, { type: 'add', preset: 'box' })).toBe(state)
  })

  it('never reuses an id after a removal', () => {
    const one = withBubble('box').state
    const id = only(one).id
    const next = run(one, { type: 'remove', id }, { type: 'add', preset: 'box' })
    expect(only(next).id).not.toBe(id)
  })
})

describe('defaultTail', () => {
  it('goes above when there is no room below', () => {
    const [, y] = defaultTail([0.3, 0.8, 0.7, 1])
    expect(y).toBeLessThan(0.8)
  })

  it('stays inside the image', () => {
    for (const box of [
      [0, 0, 1, 1],
      [0, 0.9, 0.2, 1],
      [0.8, 0, 1, 0.1],
    ] as const) {
      for (const v of defaultTail([...box])) {
        expect(v).toBeGreaterThanOrEqual(0)
        expect(v).toBeLessThanOrEqual(1)
      }
    }
  })
})

describe('moveTo', () => {
  it('moves the top left corner and keeps the size', () => {
    const { state, b } = withBubble('cover')
    const next = only(run(state, { type: 'moveTo', id: b.id, x: 0.1, y: 0.2 }))
    expect(next.box[0]).toBeCloseTo(0.1)
    expect(next.box[1]).toBeCloseTo(0.2)
    expect(next.box[2] - next.box[0]).toBeCloseTo(b.box[2] - b.box[0])
    expect(next.box[3] - next.box[1]).toBeCloseTo(b.box[3] - b.box[1])
  })

  it.each([
    ['left and top', -0.5, -0.5, 0, 0],
    ['right and bottom', 2, 2, 0.65, 0.82],
  ])('clamps at the %s edge', (_, x, y, wantX, wantY) => {
    const { state, b } = withBubble('cover')
    const next = only(run(state, { type: 'moveTo', id: b.id, x, y }))
    expect(next.box[0]).toBeCloseTo(wantX)
    expect(next.box[1]).toBeCloseTo(wantY)
    expect(next.box[2]).toBeLessThanOrEqual(1)
    expect(next.box[3]).toBeLessThanOrEqual(1)
  })

  it('restores the tail when a drag comes back from the edge', () => {
    const { state, b } = withBubble('balloon')
    // Drag down until the tail is clamped at the bottom, then back to the start.
    const down = run(state, { type: 'moveTo', id: b.id, x: b.box[0], y: 1, from: b })
    const back = only(run(down, { type: 'moveTo', id: b.id, x: b.box[0], y: b.box[1], from: b }))
    expect(back.box).toEqual(b.box)
    expect(back.tail).toEqual(b.tail)
  })

  it('moves the tail with the body', () => {
    const { state, b } = withBubble('balloon')
    const next = only(run(state, { type: 'moveTo', id: b.id, x: b.box[0] - 0.1, y: b.box[1] }))
    expect(next.tail?.[0]).toBeCloseTo((b.tail?.[0] ?? 0) - 0.1)
    expect(next.tail?.[1]).toBeCloseTo(b.tail?.[1] ?? 0)
  })

  it('moves the tail only by what the body moved at the edge, and keeps it inside', () => {
    const { state, b } = withBubble('balloon')
    const next = only(run(state, { type: 'moveTo', id: b.id, x: 5, y: 5 }))
    expect(next.box[2]).toBeCloseTo(1)
    expect(next.box[3]).toBeCloseTo(1)
    expect(next.tail?.[0]).toBeLessThanOrEqual(1)
    expect(next.tail?.[1]).toBeLessThanOrEqual(1)
    expect(next.tail?.[1]).toBeGreaterThanOrEqual(0)
  })

  it('is a no-op when nothing changes', () => {
    const { state, b } = withBubble('cover')
    expect(run(state, { type: 'moveTo', id: b.id, x: b.box[0], y: b.box[1] })).toBe(state)
  })

  it('ignores an unknown id', () => {
    const { state } = withBubble('cover')
    expect(run(state, { type: 'moveTo', id: 99, x: 0, y: 0 })).toBe(state)
  })
})

describe('resize', () => {
  const box = (s: AddedState) => only(s).box

  it.each([
    ['se', [0.9, 0.8], [0.325, 0.41, 0.9, 0.8]],
    ['nw', [0.1, 0.2], [0.1, 0.2, 0.675, 0.59]],
    ['ne', [0.9, 0.2], [0.325, 0.2, 0.9, 0.59]],
    ['sw', [0.1, 0.8], [0.1, 0.41, 0.675, 0.8]],
  ] as const)('%s corner follows the pointer and the opposite corner stays', (corner, to, want) => {
    const { state, b } = withBubble('cover')
    const next = box(run(state, { type: 'resize', id: b.id, corner, to: [...to] }))
    want.forEach((v, i) => {
      expect(next[i]).toBeCloseTo(v)
    })
  })

  it('clamps to the image', () => {
    const { state, b } = withBubble('cover')
    const se = box(run(state, { type: 'resize', id: b.id, corner: 'se', to: [3, 3] }))
    expect([se[2], se[3]]).toEqual([1, 1])
    const nw = box(run(state, { type: 'resize', id: b.id, corner: 'nw', to: [-3, -3] }))
    expect([nw[0], nw[1]]).toEqual([0, 0])
  })

  it('stops at the minimum size instead of flipping', () => {
    const { state, b } = withBubble('cover')
    const [minW, minH] = minSize(640, 480)
    const se = box(run(state, { type: 'resize', id: b.id, corner: 'se', to: [0, 0] }))
    expect(se[2] - se[0]).toBeCloseTo(minW)
    expect(se[3] - se[1]).toBeCloseTo(minH)
    expect(se[0]).toBeCloseTo(b.box[0])
    const nw = box(run(state, { type: 'resize', id: b.id, corner: 'nw', to: [1, 1] }))
    expect(nw[2] - nw[0]).toBeCloseTo(minW)
    expect(nw[3] - nw[1]).toBeCloseTo(minH)
    expect(nw[2]).toBeCloseTo(b.box[2])
  })

  it('keeps the minimum above the renderer limit on a tall and a wide image', () => {
    for (const size of [
      { w: 300, h: 1200 },
      { w: 1200, h: 300 },
      { w: 500, h: 500 },
    ]) {
      const { state, b } = withBubble('cover', size)
      const next = box(run(state, { type: 'resize', id: b.id, corner: 'se', to: [0, 0] }))
      const short = Math.min(size.w, size.h)
      expect((next[2] - next[0]) * size.w).toBeGreaterThanOrEqual(0.04 * short)
      expect((next[3] - next[1]) * size.h).toBeGreaterThanOrEqual(0.04 * short)
    }
  })

  it('leaves the tail where it is', () => {
    const { state, b } = withBubble('balloon')
    expect(only(run(state, { type: 'resize', id: b.id, corner: 'se', to: [0.9, 0.9] })).tail).toEqual(b.tail)
  })
})

describe('moveTail', () => {
  it('moves the tip and holds it inside the image', () => {
    const { state, b } = withBubble('balloon')
    expect(only(run(state, { type: 'moveTail', id: b.id, to: [0.2, 0.9] })).tail).toEqual([0.2, 0.9])
    expect(only(run(state, { type: 'moveTail', id: b.id, to: [-1, 4] })).tail).toEqual([0, 1])
    expect(only(run(state, { type: 'moveTail', id: b.id, to: [7, -4] })).tail).toEqual([1, 0])
  })

  it('does nothing without a tail or for a blend', () => {
    const box = withBubble('box')
    expect(run(box.state, { type: 'moveTail', id: box.b.id, to: [0.2, 0.2] })).toBe(box.state)
    const cover = withBubble('cover')
    expect(run(cover.state, { type: 'moveTail', id: cover.b.id, to: [0.2, 0.2] })).toBe(cover.state)
  })
})

describe('kind, style and tail', () => {
  it('switches shape and keeps the geometry', () => {
    const { state, b } = withBubble('balloon')
    const next = only(run(state, { type: 'setKind', id: b.id, kind: 'box' }))
    expect(next.kind).toBe('box')
    expect(next.box).toEqual(b.box)
    expect(next.tail).toEqual(b.tail)
  })

  it('drops the tail when the style becomes blend', () => {
    const { state, b } = withBubble('balloon')
    const next = only(run(state, { type: 'setStyle', id: b.id, style: 'blend' }))
    expect(next.style).toBe('blend')
    expect(next.tail).toBeNull()
  })

  it('does not bring a tail back for balloon; the tail switch does', () => {
    const { state, b } = withBubble('cover')
    const balloon = run(state, { type: 'setStyle', id: b.id, style: 'balloon' })
    expect(only(balloon).tail).toBeNull()
    const tailed = only(run(balloon, { type: 'toggleTail', id: b.id }))
    expect(tailed.tail).toEqual(defaultTail(tailed.box))
    expect(only(run(balloon, { type: 'toggleTail', id: b.id }, { type: 'toggleTail', id: b.id })).tail).toBeNull()
  })

  it('refuses a tail on a blend', () => {
    const { state, b } = withBubble('cover')
    expect(run(state, { type: 'toggleTail', id: b.id })).toBe(state)
  })

  it('returns the same state for a repeated style or kind', () => {
    const { state, b } = withBubble('balloon')
    expect(run(state, { type: 'setStyle', id: b.id, style: 'balloon' })).toBe(state)
    expect(run(state, { type: 'setKind', id: b.id, kind: 'oval' })).toBe(state)
  })
})

describe('text, select, remove', () => {
  it('sets text', () => {
    const { state, b } = withBubble('box')
    expect(only(run(state, { type: 'setText', id: b.id, text: 'hello' })).text).toBe('hello')
  })

  it('selects only bubbles that exist', () => {
    const { state, b } = withBubble('box')
    expect(run(state, { type: 'select', id: null }).selected).toBeNull()
    expect(run(state, { type: 'select', id: 42 }).selected).toBeNull()
    expect(run(state, { type: 'select', id: null }, { type: 'select', id: b.id }).selected).toBe(b.id)
  })

  it('clears the selection when the selected bubble goes, and keeps it otherwise', () => {
    const two = run(initAdded({ w: 640, h: 480 }), { type: 'add', preset: 'box' }, { type: 'add', preset: 'cover' })
    const [first, second] = two.bubbles
    expect(two.selected).toBe(second?.id)
    expect(run(two, { type: 'remove', id: second?.id ?? 0 }).selected).toBeNull()
    const kept = run(two, { type: 'remove', id: first?.id ?? 0 })
    expect(kept.selected).toBe(second?.id)
    expect(kept.bubbles).toHaveLength(1)
  })

  it('ignores removing an unknown id', () => {
    const { state } = withBubble('box')
    expect(run(state, { type: 'remove', id: 99 })).toBe(state)
  })

  it('allows adding again after the limit when one is removed', () => {
    let state = initAdded({ w: 640, h: 480 })
    for (let i = 0; i < MAX_ADDED; i++) state = run(state, { type: 'add', preset: 'box' })
    state = run(state, { type: 'remove', id: state.bubbles[0]?.id ?? 0 }, { type: 'add', preset: 'box' })
    expect(state.bubbles).toHaveLength(MAX_ADDED)
  })
})

describe('toRenderer', () => {
  it('sends the tail for balloons only', () => {
    const { state, b } = withBubble('balloon')
    expect(toRenderer(state.bubbles)[0]?.tail).toEqual(b.tail)
    // A blend carrying a stale tail is still sent without it.
    const stale: PlacedBubble = { ...b, style: 'blend' }
    expect(toRenderer([stale])[0]).not.toHaveProperty('tail')
    expect(toRenderer([{ ...b, tail: null }])[0]).not.toHaveProperty('tail')
  })

  it('carries kind, style, box and text, and holds values inside [0, 1]', () => {
    const { b } = withBubble('box')
    const out = toRenderer([{ ...b, text: 'hi', box: [-0.1, 0.2, 1.2, 0.6], tail: [2, -1] }])[0]
    expect(out).toEqual({ kind: 'box', style: 'balloon', box: [0, 0.2, 1, 0.6], text: 'hi', tail: [1, 0] })
  })
})

describe('toNormalized', () => {
  it('maps a client point into the image', () => {
    expect(toNormalized(150, 120, { left: 100, top: 100, width: 200, height: 100 })).toEqual([0.25, 0.2])
  })

  it('has no answer for an empty rectangle', () => {
    expect(toNormalized(1, 1, { left: 0, top: 0, width: 0, height: 0 })).toBeNull()
  })
})
