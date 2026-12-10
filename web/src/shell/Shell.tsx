import { Link, NavLink, Outlet } from 'react-router'
import { useApiVersion } from '../api/useApiVersion'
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

function Footer() {
  const version = useApiVersion()
  return (
    <footer className="footer">
      <div className="footer-inner">
        <span>yoububl</span>
        <span className="footer-version">
          {version.status === 'ready' && (
            <>
              API {version.info.version} ({version.info.commit.slice(0, 7)}), renderer {version.info.render}
            </>
          )}
          {version.status === 'error' && 'API unavailable'}
        </span>
      </div>
    </footer>
  )
}
