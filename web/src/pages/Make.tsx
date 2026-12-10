import { Link } from 'react-router'
import { EmptyState } from '../shell/EmptyState'
import { usePageTitle } from '../shell/usePageTitle'

export function Make() {
  usePageTitle('Make')
  return (
    <>
      <div className="page-head">
        <h1>Make</h1>
      </div>
      <EmptyState
        title="No panels yet"
        action={
          <Link to="/upload" className="button">
            Upload a panel
          </Link>
        }
      >
        Panels appear here once a moderator approves them. Pick one, type into its bubbles, and post.
      </EmptyState>
    </>
  )
}
