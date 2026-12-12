import { useId, useRef } from 'react'
import type { KeyboardEvent, ReactNode } from 'react'

export interface TabSpec<T extends string> {
  id: T
  label: string
  /** Shown beside the label; undefined while it loads. */
  count?: number
}

interface TabsProps<T extends string> {
  tabs: readonly TabSpec<T>[]
  value: T
  onChange: (id: T) => void
  label: string
  children: ReactNode
}

/**
 * Tabs with counts, following the WAI-ARIA tabs pattern: arrow keys move
 * between tabs, Home and End jump, and the selected tab owns the panel.
 */
export function Tabs<T extends string>({ tabs, value, onChange, label, children }: TabsProps<T>) {
  const base = useId()
  const refs = useRef(new Map<T, HTMLButtonElement>())

  function onKeyDown(event: KeyboardEvent) {
    const at = tabs.findIndex((t) => t.id === value)
    let next = -1
    if (event.key === 'ArrowRight') next = (at + 1) % tabs.length
    else if (event.key === 'ArrowLeft') next = (at - 1 + tabs.length) % tabs.length
    else if (event.key === 'Home') next = 0
    else if (event.key === 'End') next = tabs.length - 1
    if (next < 0) return
    event.preventDefault()
    const tab = tabs[next]
    if (!tab) return
    onChange(tab.id)
    refs.current.get(tab.id)?.focus()
  }

  return (
    <div className="tabs">
      <div className="tablist" role="tablist" aria-label={label} onKeyDown={onKeyDown}>
        {tabs.map((t) => (
          <button
            key={t.id}
            ref={(el) => {
              if (el) refs.current.set(t.id, el)
              else refs.current.delete(t.id)
            }}
            id={`${base}-${t.id}`}
            type="button"
            role="tab"
            aria-selected={t.id === value}
            aria-controls={`${base}-panel`}
            tabIndex={t.id === value ? 0 : -1}
            className="tab"
            onClick={() => {
              onChange(t.id)
            }}
          >
            {t.label}
            {t.count !== undefined && (
              <>
                {' '}
                <span className="tab-count">{t.count}</span>
              </>
            )}
          </button>
        ))}
      </div>
      <div id={`${base}-panel`} role="tabpanel" aria-labelledby={`${base}-${value}`} tabIndex={-1}>
        {children}
      </div>
    </div>
  )
}
