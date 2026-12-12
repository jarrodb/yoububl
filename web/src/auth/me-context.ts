import { createContext, useContext } from 'react'
import type { Me } from '../client'

export interface MeState {
  /** The signed-in account; null while loading, on error, or signed out. */
  me: Me | null
  /** True while the account loads for the first time or reloads. */
  loading: boolean
  /** A readable message when the account could not be loaded. */
  error: string | null
  /** Loads the account again. */
  refresh: () => void
  /** Replaces the account with a newer copy the API just returned. */
  update: (me: Me) => void
}

export const MeContext = createContext<MeState | null>(null)

export function useMe(): MeState {
  const state = useContext(MeContext)
  if (!state) throw new Error('useMe needs a MeProvider')
  return state
}
