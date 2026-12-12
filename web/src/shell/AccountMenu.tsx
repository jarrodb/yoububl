import { useCallback, useEffect, useId, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { Link } from 'react-router'
import { useSignOut } from '../auth/actions'
import { isModeratorRole } from '../api/moderation'
import { useMe } from '../auth/me-context'

type Start = 'first' | 'last' | null

/**
 * The signed-in account button and its menu, following the WAI-ARIA menu
 * button pattern: arrow keys move, Home and End jump, Escape closes and
 * returns focus to the button, Tab leaves.
 */
export function AccountMenu() {
  const { me } = useMe()
  const signOut = useSignOut()
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  // Where focus lands when the menu opens: keyboard opens go into the menu,
  // pointer opens leave focus on the button.
  const start = useRef<Start>(null)
  const id = useId()
  const buttonId = `${id}-button`
  const menuId = `${id}-menu`

  const items = useCallback(
    () => Array.from(menu.current?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? []),
    [],
  )

  const focusStart = useCallback(() => {
    const list = items()
    if (start.current === 'first') list[0]?.focus()
    else if (start.current === 'last') list[list.length - 1]?.focus()
    start.current = null
  }, [items])

  useEffect(() => {
    if (open) focusStart()
  }, [open, focusStart])

  // A press outside closes without taking focus from where it landed.
  useEffect(() => {
    if (!open) return
    const onPress = (event: PointerEvent) => {
      if (event.target instanceof Node && !root.current?.contains(event.target)) setOpen(false)
    }
    document.addEventListener('pointerdown', onPress)
    return () => {
      document.removeEventListener('pointerdown', onPress)
    }
  }, [open])

  function close(returnFocus: boolean) {
    setOpen(false)
    if (returnFocus) button.current?.focus()
  }

  function onButtonKeyDown(event: KeyboardEvent) {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      start.current = event.key === 'ArrowDown' ? 'first' : 'last'
      if (open) focusStart()
      else setOpen(true)
    }
  }

  function onMenuKeyDown(event: KeyboardEvent) {
    const list = items()
    const at = list.indexOf(document.activeElement as HTMLElement)
    const go = (index: number) => {
      event.preventDefault()
      list[(index + list.length) % list.length]?.focus()
    }
    switch (event.key) {
      case 'ArrowDown':
        go(at + 1)
        break
      case 'ArrowUp':
        go(at < 0 ? list.length - 1 : at - 1)
        break
      case 'Home':
        go(0)
        break
      case 'End':
        go(list.length - 1)
        break
      case 'Tab':
        setOpen(false)
        break
    }
  }

  const label = me?.handle ?? 'Account'
  const unread = me?.unread_notifications ?? 0

  return (
    <div
      ref={root}
      className="account-menu"
      onBlur={(event) => {
        // Focus moving to another control closes the menu. A null target is
        // a press on a non-focusable spot, which the pointer listener covers.
        if (event.relatedTarget instanceof Node && !event.currentTarget.contains(event.relatedTarget)) setOpen(false)
      }}
      onKeyDown={(event) => {
        if (event.key === 'Escape' && open) {
          event.stopPropagation()
          close(true)
        }
      }}
    >
      <button
        ref={button}
        id={buttonId}
        type="button"
        className="button account-button"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        onKeyDown={onButtonKeyDown}
        onClick={(event) => {
          // A keyboard activation has no pointer position; send focus in.
          if (!open && event.detail === 0) start.current = 'first'
          setOpen(!open)
        }}
      >
        <span className="account-label">{label}</span>
        {unread > 0 && (
          <span className="account-unread" aria-label={`, ${String(unread)} unread notifications`}>
            {unread}
          </span>
        )}
        <svg className="account-caret" viewBox="0 0 10 6" width="10" height="6" aria-hidden="true" focusable="false">
          <path d="M1 1l4 4 4-4" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </button>
      {open && (
        <div ref={menu} id={menuId} className="menu" role="menu" aria-labelledby={buttonId} onKeyDown={onMenuKeyDown}>
          <Link
            to="/account"
            role="menuitem"
            tabIndex={-1}
            className="menu-item"
            onClick={() => {
              close(true)
            }}
          >
            Account
          </Link>
          <Link
            to="/account/memes"
            role="menuitem"
            tabIndex={-1}
            className="menu-item"
            onClick={() => {
              close(true)
            }}
          >
            My memes
          </Link>
          <Link
            to="/boards"
            role="menuitem"
            tabIndex={-1}
            className="menu-item"
            onClick={() => {
              close(true)
            }}
          >
            Boards
          </Link>
          <Link
            to="/account/notifications"
            role="menuitem"
            tabIndex={-1}
            className="menu-item"
            onClick={() => {
              close(true)
            }}
          >
            Notifications
            {unread > 0 && (
              <span className="menu-badge" aria-label={`, ${String(unread)} unread`}>
                {unread}
              </span>
            )}
          </Link>
          {isModeratorRole(me?.role) && (
            <Link
              to="/mod"
              role="menuitem"
              tabIndex={-1}
              className="menu-item"
              onClick={() => {
                close(true)
              }}
            >
              Moderation
            </Link>
          )}
          <button
            type="button"
            role="menuitem"
            tabIndex={-1}
            className="menu-item"
            onClick={() => {
              close(false)
              void signOut()
            }}
          >
            Sign out
          </button>
        </div>
      )}
    </div>
  )
}
