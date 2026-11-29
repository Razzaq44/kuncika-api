import type { ComponentProps } from 'react'

type Props = ComponentProps<'button'> & { busy?: boolean }

export function Button({ busy = false, disabled, children, ...rest }: Props) {
  return (
    <button {...rest} disabled={busy || disabled} aria-busy={busy || undefined}>
      <span className="btn-label">{children}</span>
      {busy && <span className="btn-spinner" aria-hidden="true" />}
    </button>
  )
}
