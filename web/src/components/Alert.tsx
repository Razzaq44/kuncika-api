import type { ReactNode } from 'react'

type Kind = 'error' | 'success' | 'warning'

const lead: Record<Kind, string> = { error: 'Something went wrong', success: 'Done', warning: 'Before you continue' }

export function Alert({ kind, title, children }: { kind: Kind; title?: string; children: ReactNode }) {
  return (
    <div className={`alert alert-${kind}`} role={kind === 'error' ? 'alert' : 'status'}>
      <strong>{title ?? lead[kind]}</strong>
      <div>{children}</div>
    </div>
  )
}
