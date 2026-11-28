'use client'

import type { ReactNode } from 'react'
import { AuthProvider } from '../src/auth/AuthContext'
import { Layout } from '../src/components/Layout'
import { BrandProvider } from '../src/lib/BrandContext'

export function Providers({ brand, children }: { brand: string; children: ReactNode }) {
  return (
    <BrandProvider name={brand}>
      <AuthProvider>
        <Layout>{children}</Layout>
      </AuthProvider>
    </BrandProvider>
  )
}
