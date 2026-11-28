import type { Metadata } from 'next'
import { siteName } from '../src/lib/site'
import { NotFoundPage } from '../src/views/NotFoundPage'

export const metadata: Metadata = { title: { absolute: `Page not found · ${siteName}` }, robots: { index: false } }

export default function NotFound() {
  return <NotFoundPage />
}
