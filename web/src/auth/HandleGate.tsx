import { Navigate, useLocation } from 'react-router'
import { useMe } from './me-context'

/**
 * A signed-in account with no handle goes to /welcome to pick one. A
 * suspended account cannot set one, so it is not held there.
 */
export function HandleGate() {
  const { me } = useMe()
  const { pathname, search } = useLocation()
  if (me?.handle !== null || me.status === 'suspended' || pathname === '/welcome') return null
  return <Navigate to="/welcome" replace state={{ returnTo: pathname + search }} />
}
