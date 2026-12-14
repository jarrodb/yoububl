import { useAuth0 } from '@auth0/auth0-react'
import { useEffect, useRef } from 'react'
import type { MouseEvent } from 'react'
import { Link, NavLink, Outlet, useLocation, useMatch } from 'react-router'
import { useSignIn } from '../auth/actions'
import { HandleGate } from '../auth/HandleGate'
import { useMe } from '../auth/me-context'
import { AccountMenu } from './AccountMenu'
import { Wordmark } from './Wordmark'

export function Shell() {
  return (
    <>
      <header className="topbar">
        <div className="topbar-inner">
          <Link to="/" className="brand">
            <Wordmark />
          </Link>
          <nav aria-label="Primary" className="nav">
            <NavLink to="/" end>
              Funnies
            </NavLink>
            <NavLink to="/make">Make</NavLink>
            <NavLink to="/upload">Upload</NavLink>
          </nav>
          <AccountSlot />
        </div>
      </header>
      {/* Before main, so on a phone it comes first in keyboard order; CSS fixes it to the bottom. */}
      <TabBar />
      <SuspendedNotice />
      <HandleGate />
      <main className="page">
        <Outlet />
      </main>
      <Footer />
    </>
  )
}

// Phones only: the primary nav at the bottom, Make one as the bubble button.
function TabBar() {
  // A board page belongs to the Boards tab too.
  const boardsList = useMatch('/boards')
  const boardPage = useMatch('/b/:id')
  const inBoards = boardsList !== null || boardPage !== null
  // A tapped tab opens its screen at the top. The scroll waits for the new
  // location, so Back still finds the old page where it was, and a modified
  // click (new tab or window) leaves this page alone.
  const location = useLocation()
  const tapped = useRef(false)
  useEffect(() => {
    if (!tapped.current) return
    tapped.current = false
    window.scrollTo({ top: 0 })
  }, [location.key])
  const tap = (path: string) => (e: MouseEvent) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    // Tapping the tab already open just goes back to its top.
    if (path === location.pathname) window.scrollTo({ top: 0 })
    else tapped.current = true
  }
  return (
    <nav aria-label="Tabs" className="tabbar">
      <NavLink to="/" end onClick={tap('/')}>
        <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
          <path d="M4 5h16v11H9l-5 4z" fill="currentColor" />
        </svg>
        Funnies
      </NavLink>
      <NavLink to="/make" className="tabbar-make" onClick={tap('/make')}>
        <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
          <path d="M12 5v14M5 12h14" stroke="currentColor" strokeWidth="3" strokeLinecap="round" />
        </svg>
        Make one
      </NavLink>
      <Link to="/boards" aria-current={inBoards ? 'page' : undefined} onClick={tap('/boards')}>
        <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
          <rect x="4" y="4" width="7" height="7" rx="2" fill="currentColor" />
          <rect x="13" y="4" width="7" height="7" rx="2" fill="currentColor" />
          <rect x="4" y="13" width="7" height="7" rx="2" fill="currentColor" />
          <rect x="13" y="13" width="7" height="7" rx="2" fill="currentColor" />
        </svg>
        Boards
      </Link>
    </nav>
  )
}

// Holds the button's width while Auth0 works out whether a session exists, so
// the bar does not shift.
function AccountSlot() {
  const { isLoading, isAuthenticated } = useAuth0()
  const signIn = useSignIn()
  if (isLoading) return <span className="account-slot" aria-hidden="true" />
  if (!isAuthenticated) {
    return (
      <button
        type="button"
        className="button"
        onClick={() => {
          void signIn()
        }}
      >
        Sign in
      </button>
    )
  }
  return <AccountMenu />
}

function SuspendedNotice() {
  const { me } = useMe()
  if (me?.status !== 'suspended') return null
  return (
    <p className="notice" role="status">
      Your account is suspended. You can look around, but you cannot save or post.
    </p>
  )
}

// Build and renderer versions are for debugging: GET /api/v1/version.
function Footer() {
  return (
    <footer className="footer">
      <div className="footer-inner">
        <span>yoububl</span>
        <span className="footer-note">Old comics, new jokes. Every panel is public domain.</span>
      </div>
    </footer>
  )
}
