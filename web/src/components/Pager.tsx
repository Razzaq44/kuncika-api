type Props = { page: number; perPage: number; total: number; onPage: (page: number) => void }

export function Pager({ page, perPage, total, onPage }: Props) {
  const pages = Math.max(1, Math.ceil(total / perPage))
  if (pages === 1) return null
  return (
    <nav className="pager" aria-label="Pages">
      <button type="button" className="btn" disabled={page <= 1} aria-describedby="pager-status" onClick={() => onPage(page - 1)}>
        Previous page
      </button>
      <span id="pager-status" aria-live="polite">
        Page {page} of {pages}
      </span>
      <button type="button" className="btn" disabled={page >= pages} aria-describedby="pager-status" onClick={() => onPage(page + 1)}>
        Next page
      </button>
    </nav>
  )
}
