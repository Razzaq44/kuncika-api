import type { ReactNode } from 'react'
import type { ApiError } from '../api/errors'

export function LoadingState({ label, shape = 'detail' }: { label: string; shape?: 'list' | 'detail' }) {
  const rows = shape === 'list' ? 3 : 1
  return (
    <div role="status">
      <p className="visually-hidden">{label}…</p>
      <div className="skeleton" aria-hidden="true">
        {Array.from({ length: rows }, (_, index) => (
          <div key={index} className="skeleton-row">
            <div className="skeleton-photo" />
            <div className="stack-small">
              <div className="skeleton-bar skeleton-bar-wide" />
              <div className="skeleton-bar" />
              <div className="skeleton-bar skeleton-bar-short" />
            </div>
            <div className="skeleton-bar skeleton-bar-short" />
          </div>
        ))}
      </div>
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
