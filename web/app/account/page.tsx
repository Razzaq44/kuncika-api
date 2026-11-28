import type { Metadata } from 'next'
import { RequireAuth } from '../../src/auth/RequireAuth'
import { AccountPage } from '../../src/views/AccountPage'

export const metadata: Metadata = { title: 'Account', robots: { index: false } }

export default function Page() {
  return (
    <RequireAuth>
      <AccountPage />
    </RequireAuth>
  )
}
