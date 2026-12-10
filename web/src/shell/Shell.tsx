import { useAuth0 } from '@auth0/auth0-react'
import { Link, NavLink, Outlet } from 'react-router'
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
      <SuspendedNotice />
      <HandleGate />
      <main className="page">
        <Outlet />
      </main>
      <Footer />
    </>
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
