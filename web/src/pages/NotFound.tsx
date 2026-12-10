import { Link } from 'react-router'
import { usePageTitle } from '../shell/usePageTitle'

export function NotFound() {
  usePageTitle('Page not found')
  return (
    <section className="empty">
      <h1>Page not found</h1>
      <p>That address does not lead anywhere on yoububl.</p>
      <Link to="/" className="button">
        Go to Funnies
      </Link>
    </section>
  )
}
