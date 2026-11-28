import type { Metadata } from 'next'
import { RegisterPage } from '../../src/views/RegisterPage'

export const metadata: Metadata = { title: 'Create an account', robots: { index: false } }

export default function Page() {
  return <RegisterPage />
}
