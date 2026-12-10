import { Link, NavLink, Outlet } from 'react-router'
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
          {/* Disabled until phase 2 (Auth0 sign-in) wires it to loginWithRedirect. */}
          <button type="button" className="button" disabled>
            Sign in
          </button>
        </div>
      </header>
      <main className="page">
        <Outlet />
      </main>
      <Footer />
    </>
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
