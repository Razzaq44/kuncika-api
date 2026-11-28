import type { Metadata } from 'next'
import { RequireAuth } from '../../../src/auth/RequireAuth'
import { BookingPage } from '../../../src/views/BookingPage'

export const metadata: Metadata = { title: 'Booking', robots: { index: false } }

export default function Page() {
  return (
    <RequireAuth>
      <BookingPage />
    </RequireAuth>
  )
}
