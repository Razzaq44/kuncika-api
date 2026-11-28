import type { Metadata } from 'next'
import { ForgotPasswordPage } from '../../src/views/ForgotPasswordPage'

export const metadata: Metadata = { title: 'Forgot your password', robots: { index: false } }

export default function Page() {
  return <ForgotPasswordPage />
}
