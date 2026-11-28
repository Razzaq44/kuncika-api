'use client'

import { Link } from '~nav'
import { EmptyState } from '../components/States'
import { useTitle } from '../lib/useTitle'

export function NotFoundPage() {
  useTitle('Page not found')
  return (
    <EmptyState
      title="We could not find that page"
      action={
        <Link className="btn btn-primary" to="/">
          Find a car
        </Link>
      }
    >
      The address may be mistyped or the page may have moved.
    </EmptyState>
  )
}
