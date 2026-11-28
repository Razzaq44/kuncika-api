import type { Metadata } from 'next'
import { RequireAuth } from '../../src/auth/RequireAuth'
import { BookingsPage } from '../../src/views/BookingsPage'

export const metadata: Metadata = { title: 'My bookings', robots: { index: false } }

export default function Page() {
  return (
    <RequireAuth>
      <BookingsPage />
    </RequireAuth>
  )
}
