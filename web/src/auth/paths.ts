/** The page the visitor is on, including query and hash. */
export function currentPath(): string {
  return window.location.pathname + window.location.search + window.location.hash
}

/**
 * Only same-origin paths survive: a crafted appState or router state must not
 * send the visitor off site or back into the sign-in callback.
 */
export function safeReturnTo(path: unknown, fallback = '/'): string {
  if (typeof path !== 'string') return fallback
  if (!/^\/(?![/\\])/.test(path)) return fallback
  if (path === '/welcome' || path.startsWith('/welcome?')) return fallback
  return path
}
