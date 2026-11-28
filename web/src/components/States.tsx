import type { ReactNode } from 'react'
import type { ApiError } from '../api/errors'

export function LoadingState({ label }: { label: string }) {
  return (
    <div className="state" role="status">
      <p className="spinner-text">{label}…</p>
    </div>
  )
}

export function ErrorState({ title, error, onRetry }: { title: string; error: ApiError; onRetry?: () => void }) {
  return (
    <div className="state" role="alert">
      <h2>{title}</h2>
      <p>{error.message}</p>
      {onRetry && (
        <button type="button" className="btn" onClick={onRetry}>
          Try again
        </button>
      )}
    </div>
  )
}

export function EmptyState({ title, children, action }: { title: string; children: ReactNode; action?: ReactNode }) {
  return (
    <div className="state">
      <h2>{title}</h2>
      <p>{children}</p>
      {action}
    </div>
  )
}
