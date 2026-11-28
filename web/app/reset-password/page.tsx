import type { Metadata } from 'next'
import { ResetPasswordPage } from '../../src/views/ResetPasswordPage'

export const metadata: Metadata = { title: 'Choose a new password', robots: { index: false } }

export default function Page() {
  return <ResetPasswordPage />
}
