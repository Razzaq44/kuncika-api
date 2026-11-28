import type { Metadata } from 'next'
import { VerifyEmailPage } from '../../src/views/VerifyEmailPage'

export const metadata: Metadata = { title: 'Verify your email', robots: { index: false } }

export default function Page() {
  return <VerifyEmailPage />
}
