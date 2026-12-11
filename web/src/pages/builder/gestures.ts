import type { PointerEvent } from 'react'
import { toNormalized } from './added'
import type { Point } from './added'

/** Movement, as a share of the image, before a press counts as a drag. */
const DRAG_SLOP = 0.004

export interface Gesture {
  onStart?: () => void
  /** p is the pointer, start where it went down; both normalized to the image. */
  onMove: (p: Point, start: Point) => void
  /** moved is false for a tap or a cancelled press. */
  onEnd?: (moved: boolean) => void
}

interface Active {
  pointerId: number
  start: Point
  moved: boolean
  gesture: Gesture
}

/**
 * Turns pointer events on any element into one gesture at a time. Uses
 * pointer capture, so a drag keeps working when the pointer leaves the
 * element, with a mouse or a finger.
 */
export class Gestures {
  private layer: HTMLElement | null = null
  private active: Active | null = null

  /** The element whose box is the image, set from its ref callback. */
  setLayer(el: HTMLElement | null): void {
    this.layer = el
  }

  private point(e: { clientX: number; clientY: number }): Point | null {
    const rect = this.layer?.getBoundingClientRect()
    return rect ? toNormalized(e.clientX, e.clientY, rect) : null
  }

  private finish(e: PointerEvent<HTMLElement>, completed: boolean): void {
    const a = this.active
    if (a?.pointerId !== e.pointerId) return
    this.active = null
    if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId)
    a.gesture.onEnd?.(completed && a.moved)
  }

  props(gesture: Gesture) {
    return {
      onPointerDown: (e: PointerEvent<HTMLElement>) => {
        if (this.active || (e.pointerType === 'mouse' && e.button !== 0)) return
        const p = this.point(e)
        if (!p) return
        e.currentTarget.setPointerCapture(e.pointerId)
        this.active = { pointerId: e.pointerId, start: p, moved: false, gesture }
        gesture.onStart?.()
      },
      onPointerMove: (e: PointerEvent<HTMLElement>) => {
        const a = this.active
        if (a?.pointerId !== e.pointerId) return
        const p = this.point(e)
        if (!p) return
        if (Math.hypot(p[0] - a.start[0], p[1] - a.start[1]) > DRAG_SLOP) a.moved = true
        if (a.moved) a.gesture.onMove(p, a.start)
      },
      onPointerUp: (e: PointerEvent<HTMLElement>) => {
        this.finish(e, true)
      },
      onPointerCancel: (e: PointerEvent<HTMLElement>) => {
        this.finish(e, false)
      },
    }
  }
}
