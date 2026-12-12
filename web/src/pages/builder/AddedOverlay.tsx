import { useState } from 'react'
import type { Dispatch, KeyboardEvent, RefObject } from 'react'
import type { AddedAction, Corner, PlacedBubble, Point } from './added'
import { Gestures } from './gestures'

const NUDGE = 0.01
const NUDGE_BIG = 0.05

const CORNERS: Corner[] = ['nw', 'ne', 'sw', 'se']

function cornerPoint(box: PlacedBubble['box'], corner: Corner): Point {
  return [corner === 'nw' || corner === 'sw' ? box[0] : box[2], corner === 'nw' || corner === 'ne' ? box[1] : box[3]]
}

interface Props {
  bubbles: PlacedBubble[]
  selected: number | null
  dispatch: Dispatch<AddedAction>
  onRemove: (id: number) => void
  /** A tap on the selected bubble, or Enter on a focused one. */
  onActivate: (id: number) => void
  buttonRefs: RefObject<Map<number, HTMLButtonElement>>
}

/**
 * Direct manipulation for the added bubbles. Absolutely positioned elements
 * over the canvas, in percent of the image. Drag the body to move, a corner
 * to resize, the dot to move a balloon's tail.
 */
export function AddedOverlay({ bubbles, selected, dispatch, onRemove, onActivate, buttonRefs }: Props) {
  const [gestures] = useState(() => new Gestures())

  function keyDown(e: KeyboardEvent<HTMLButtonElement>, b: PlacedBubble) {
    const step = e.shiftKey ? NUDGE_BIG : NUDGE
    const dx = e.key === 'ArrowLeft' ? -step : e.key === 'ArrowRight' ? step : 0
    const dy = e.key === 'ArrowUp' ? -step : e.key === 'ArrowDown' ? step : 0
    if (dx !== 0 || dy !== 0) {
      e.preventDefault()
      dispatch({ type: 'moveTo', id: b.id, x: b.box[0] + dx, y: b.box[1] + dy })
    } else if (e.key === 'Delete' || e.key === 'Backspace') {
      e.preventDefault()
      onRemove(b.id)
    }
  }

  const sel = bubbles.find((b) => b.id === selected)
  const index = (id: number) => bubbles.findIndex((b) => b.id === id) + 1

  return (
    <div
      ref={(el) => {
        gestures.setLayer(el)
      }}
      className="added-layer"
    >
      {bubbles.map((b) => (
        <button
          key={b.id}
          ref={(el) => {
            if (el) buttonRefs.current.set(b.id, el)
            else buttonRefs.current.delete(b.id)
          }}
          type="button"
          className="added-hit"
          data-kind={b.kind}
          data-selected={b.id === selected || undefined}
          style={{
            left: `${b.box[0] * 100}%`,
            top: `${b.box[1] * 100}%`,
            width: `${(b.box[2] - b.box[0]) * 100}%`,
            height: `${(b.box[3] - b.box[1]) * 100}%`,
          }}
          aria-label={`Added bubble ${index(b.id)}`}
          aria-pressed={b.id === selected}
          onFocus={() => {
            dispatch({ type: 'select', id: b.id })
          }}
          onKeyDown={(e) => {
            keyDown(e, b)
          }}
          onClick={(e) => {
            // Enter or Space; a pointer tap is handled on release.
            if (e.detail === 0) {
              dispatch({ type: 'select', id: b.id })
              onActivate(b.id)
            }
          }}
          {...gestures.props({
            onStart: () => {
              dispatch({ type: 'select', id: b.id })
            },
            onMove: (p, start) => {
              dispatch({ type: 'moveTo', id: b.id, x: b.box[0] + p[0] - start[0], y: b.box[1] + p[1] - start[1], from: b })
            },
            onEnd: (moved) => {
              if (!moved && b.id === selected) onActivate(b.id)
            },
          })}
        />
      ))}
      {sel &&
        CORNERS.map((corner) => {
          const at = cornerPoint(sel.box, corner)
          return (
            <div
              key={corner}
              className="added-handle"
              data-corner={corner}
              style={{ left: `${at[0] * 100}%`, top: `${at[1] * 100}%` }}
              {...gestures.props({
                onMove: (p, start) => {
                  dispatch({ type: 'resize', id: sel.id, corner, to: [at[0] + p[0] - start[0], at[1] + p[1] - start[1]] })
                },
              })}
            />
          )
        })}
      {sel?.style === 'balloon' && sel.tail && (
        <div
          className="added-handle added-handle-tail"
          style={{ left: `${sel.tail[0] * 100}%`, top: `${sel.tail[1] * 100}%` }}
          {...gestures.props({
            onMove: (p, start) => {
              if (!sel.tail) return
              dispatch({ type: 'moveTail', id: sel.id, to: [sel.tail[0] + p[0] - start[0], sel.tail[1] + p[1] - start[1]] })
            },
          })}
        />
      )}
    </div>
  )
}
