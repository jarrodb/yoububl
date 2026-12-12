import type { Dispatch, RefObject } from 'react'
import { MAX_ADDED } from '../../render/protocol'
import type { LetteredArea } from '../../render/protocol'
import type { AddedAction, Kind, PlacedBubble, Preset, Style } from './added'

interface AddBarProps {
  count: number
  disabled: boolean
  onAdd: (preset: Preset) => void
  firstRef: RefObject<HTMLButtonElement | null>
}

/** Balloon, Box and Cover: where a new bubble starts. */
export function AddBar({ count, disabled, onAdd, firstRef }: AddBarProps) {
  const full = count >= MAX_ADDED
  return (
    <div className="add-bar" role="group" aria-label="Add">
      <span className="add-bar-label" aria-hidden="true">
        Add
      </span>
      <button
        ref={firstRef}
        type="button"
        className="button"
        disabled={disabled || full}
        onClick={() => {
          onAdd('balloon')
        }}
      >
        Balloon
      </button>
      <button
        type="button"
        className="button"
        disabled={disabled || full}
        onClick={() => {
          onAdd('box')
        }}
      >
        Box
      </button>
      <button
        type="button"
        className="button"
        disabled={disabled || full}
        onClick={() => {
          onAdd('cover')
        }}
      >
        Cover
      </button>
      {full && <p className="field-note add-bar-note">That is the most a meme can add.</p>}
    </div>
  )
}

interface Option<T extends string> {
  value: T
  label: string
}

function Segmented<T extends string>({
  name,
  label,
  value,
  options,
  onChange,
}: {
  name: string
  label: string
  value: T
  options: Option<T>[]
  onChange: (v: T) => void
}) {
  return (
    <div className="added-control">
      <span className="added-control-label" id={`${name}-label`}>
        {label}
      </span>
      <div className="segmented" role="radiogroup" aria-labelledby={`${name}-label`}>
        {options.map((o) => (
          <label key={o.value}>
            <input
              type="radio"
              name={name}
              value={o.value}
              checked={value === o.value}
              onChange={() => {
                onChange(o.value)
              }}
            />
            <span>{o.label}</span>
          </label>
        ))}
      </div>
    </div>
  )
}

const KINDS: Option<Kind>[] = [
  { value: 'oval', label: 'Oval' },
  { value: 'box', label: 'Box' },
]
const STYLES: Option<Style>[] = [
  { value: 'balloon', label: 'Balloon' },
  { value: 'blend', label: 'Blend' },
]

interface FieldsProps {
  bubbles: PlacedBubble[]
  selected: number | null
  resultFor: (id: number) => LetteredArea | undefined
  dispatch: Dispatch<AddedAction>
  onRemove: (id: number) => void
  fieldRefs: RefObject<Map<number, HTMLTextAreaElement>>
  onFieldFocus: (id: number) => void
}

/** One section per added bubble: its text, shape, style, tail and Remove. */
export function AddedFields({ bubbles, selected, resultFor, dispatch, onRemove, fieldRefs, onFieldFocus }: FieldsProps) {
  if (bubbles.length === 0) return null
  return (
    <ol className="bubble-fields added-fields">
      {bubbles.map((b, i) => {
        const result = resultFor(b.id)
        const n = i + 1
        return (
          <li key={b.id} data-selected={b.id === selected || undefined}>
            <label htmlFor={`added-${b.id}`}>Added bubble {n}</label>
            <textarea
              id={`added-${b.id}`}
              ref={(el) => {
                if (el) fieldRefs.current.set(b.id, el)
                else fieldRefs.current.delete(b.id)
              }}
              rows={2}
              maxLength={2000}
              value={b.text}
              placeholder="Type a line"
              onFocus={() => {
                onFieldFocus(b.id)
              }}
              onChange={(e) => {
                dispatch({ type: 'setText', id: b.id, text: e.target.value })
              }}
            />
            {result?.overflow && <p className="field-note">This bubble is full.</p>}
            {b.style === 'blend' && result?.busy && (
              <div className="added-busy">
                <p className="field-note">The art behind this is busy. Balloon style will look cleaner.</p>
                <button
                  type="button"
                  className="button"
                  onClick={() => {
                    dispatch({ type: 'setStyle', id: b.id, style: 'balloon' })
                  }}
                >
                  Use balloon
                </button>
              </div>
            )}
            <div className="added-controls">
              <Segmented
                name={`added-${b.id}-shape`}
                label="Shape"
                value={b.kind}
                options={KINDS}
                onChange={(kind) => {
                  dispatch({ type: 'setKind', id: b.id, kind })
                }}
              />
              <Segmented
                name={`added-${b.id}-style`}
                label="Style"
                value={b.style}
                options={STYLES}
                onChange={(style) => {
                  dispatch({ type: 'setStyle', id: b.id, style })
                }}
              />
              {b.style === 'balloon' && (
                <label className="switch">
                  <input
                    type="checkbox"
                    role="switch"
                    checked={b.tail !== null}
                    onChange={() => {
                      dispatch({ type: 'toggleTail', id: b.id })
                    }}
                  />
                  <span className="switch-track" aria-hidden="true" />
                  <span>Tail</span>
                </label>
              )}
              <button
                type="button"
                className="button added-remove"
                aria-label={`Remove added bubble ${n}`}
                onClick={() => {
                  onRemove(b.id)
                }}
              >
                Remove
              </button>
            </div>
          </li>
        )
      })}
    </ol>
  )
}
