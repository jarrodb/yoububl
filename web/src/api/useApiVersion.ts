import { useEffect, useState } from 'react'
import { getVersion } from '../client'

export interface VersionInfo {
  version: string
  commit: string
  render: string
}

export type ApiVersion =
  | { status: 'loading' }
  | { status: 'ready'; info: VersionInfo }
  | { status: 'error' }

export function useApiVersion(): ApiVersion {
  const [state, setState] = useState<ApiVersion>({ status: 'loading' })
  useEffect(() => {
    const abort = new AbortController()
    getVersion({ signal: abort.signal })
      .then(({ data }) => {
        if (abort.signal.aborted) return
        setState(data ? { status: 'ready', info: data } : { status: 'error' })
      })
      .catch(() => {
        if (!abort.signal.aborted) setState({ status: 'error' })
      })
    return () => {
      abort.abort()
    }
  }, [])
  return state
}
