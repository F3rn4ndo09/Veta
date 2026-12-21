import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { api, ApiError, type Me } from '../api'

interface SessionValue {
  /** undefined while loading, null when signed out. */
  me: Me | null | undefined
  refresh: () => Promise<Me | null>
  logout: () => Promise<void>
  /** Forget the session locally (after a 401). */
  clear: () => void
  can: (permission: string) => boolean
}

const SessionContext = createContext<SessionValue | null>(null)

export function SessionProvider({ children }: { children: ReactNode }) {
  const [me, setMe] = useState<Me | null | undefined>(undefined)

  const refresh = useCallback(async () => {
    try {
      const m = await api.get<Me>('/auth/me')
      setMe(m)
      return m
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        setMe(null)
        return null
      }
      throw e
    }
  }, [])

  const logout = useCallback(async () => {
    try {
      await api.post('/auth/logout')
    } finally {
      setMe(null)
    }
  }, [])

  useEffect(() => {
    refresh().catch(() => setMe(null))
  }, [refresh])

  const clear = useCallback(() => setMe(null), [])

  const can = useCallback((p: string) => !!me?.permissions.includes(p), [me])

  return <SessionContext.Provider value={{ me, refresh, logout, clear, can }}>{children}</SessionContext.Provider>
}

export function useSession(): SessionValue {
  const v = useContext(SessionContext)
  if (!v) throw new Error('useSession outside SessionProvider')
  return v
}
