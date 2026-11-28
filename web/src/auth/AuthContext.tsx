'use client'

import { createContext, useCallback, useContext, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from 'react'
import { refreshSession } from '../api/client'
import * as queries from '../api/queries'
import { clearSession, getRefreshToken, getSession, setSession, setUser, subscribe, type User } from '../api/session'

type AuthValue = {
  user: User | null
  restoring: boolean
  login: (email: string, password: string) => Promise<User>
  register: (input: { email: string; password: string; full_name: string; phone?: string }) => Promise<User>
  logout: () => Promise<void>
  reloadUser: () => Promise<void>
}

const AuthContext = createContext<AuthValue | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const session = useSyncExternalStore(subscribe, getSession, getSession)
  const [restoring, setRestoring] = useState(true)

  useEffect(() => {
    if (getSession().accessToken !== null || getRefreshToken() === null) {
      setRestoring(false)
      return
    }
    void refreshSession().finally(() => setRestoring(false))
  }, [])

  const login = useCallback(async (email: string, password: string) => {
    const pair = await queries.login(email, password)
    setSession(pair.data)
    return pair.data.user
  }, [])

  const register = useCallback(
    async (input: { email: string; password: string; full_name: string; phone?: string }) => {
      await queries.register(input)
      return login(input.email, input.password)
    },
    [login],
  )

  const logout = useCallback(async () => {
    const refreshToken = getRefreshToken()
    try {
      if (refreshToken) await queries.logout(refreshToken)
    } catch {
      // Signing out locally still ends this browser's session.
    }
    clearSession()
  }, [])

  const reloadUser = useCallback(async () => {
    const me = await queries.getMe()
    setUser(me.data)
  }, [])

  const value = useMemo<AuthValue>(
    () => ({ user: session.user, restoring, login, register, logout, reloadUser }),
    [session.user, restoring, login, register, logout, reloadUser],
  )
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth(): AuthValue {
  const value = useContext(AuthContext)
  if (!value) throw new Error('useAuth needs an AuthProvider')
  return value
}
