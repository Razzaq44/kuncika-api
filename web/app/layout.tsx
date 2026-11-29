import type { Metadata, Viewport } from 'next'
import type { ReactNode } from 'react'
import { siteName, siteUrl } from '../src/lib/site'
import '@fontsource/barlow/latin-400.css'
import '@fontsource/barlow/latin-600.css'
import '../src/styles/tokens.css'
import '../src/styles/base.css'
import '../src/styles/components.css'
import { Providers } from './providers'

export const metadata: Metadata = {
  metadataBase: new URL(siteUrl),
  title: { default: siteName, template: `%s · ${siteName}` },
  description: `Rent a car from ${siteName}: pick your dates, see which cars are free, and book online.`,
  openGraph: { siteName, type: 'website', locale: 'en_ID' },
}

export const dynamic = 'force-dynamic'

export const viewport: Viewport = { width: 'device-width', initialScale: 1 }

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en">
      <body>
        <Providers brand={siteName}>{children}</Providers>
      </body>
    </html>
  )
}
