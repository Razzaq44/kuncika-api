'use client'

import type { ReactNode } from 'react'
import { Navigate, useLocation } from '~nav'
import { LoadingState } from '../components/States'
import { useAuth } from './AuthContext'

export function RequireAuth({ children }: { children: ReactNode }) {
  const { user, restoring } = useAuth()
  const location = useLocation()
  if (restoring) return <LoadingState label="Checking your session" />
  if (!user) return <Navigate to={`/login?next=${encodeURIComponent(location.pathname + location.search)}`} replace />
  return <>{children}</>
}
