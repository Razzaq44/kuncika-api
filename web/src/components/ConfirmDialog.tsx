'use client'

import { useEffect, useRef, type ReactNode } from 'react'

type Props = {
  open: boolean
  title: string
  confirmLabel: string
  keepLabel: string
  busy: boolean
  onConfirm: () => void
  onClose: () => void
  children: ReactNode
}

export function ConfirmDialog({ open, title, confirmLabel, keepLabel, busy, onConfirm, onClose, children }: Props) {
  const ref = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const dialog = ref.current
    if (!dialog) return
    if (open && !dialog.open) dialog.showModal()
    if (!open && dialog.open) dialog.close()
  }, [open])

  return (
    <dialog ref={ref} aria-labelledby="confirm-title" onCancel={(event) => { event.preventDefault(); if (!busy) onClose() }} onClose={onClose}>
      <div className="stack">
        <h2 id="confirm-title">{title}</h2>
        <div>{children}</div>
        <div className="row">
          <button type="button" className="btn btn-danger" onClick={onConfirm} disabled={busy}>
            {busy ? 'Working…' : confirmLabel}
          </button>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            {keepLabel}
          </button>
        </div>
      </div>
    </dialog>
  )
}
