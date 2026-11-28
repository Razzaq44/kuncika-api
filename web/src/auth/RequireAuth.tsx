import { Navigate, Outlet, useLocation } from 'react-router-dom'
import { LoadingState } from '../components/States'
import { useAuth } from './AuthContext'

export function RequireAuth() {
  const { user, restoring } = useAuth()
  const location = useLocation()
  if (restoring) return <LoadingState label="Checking your session" />
  if (!user) return <Navigate to={`/login?next=${encodeURIComponent(location.pathname + location.search)}`} replace />
  return <Outlet />
}
