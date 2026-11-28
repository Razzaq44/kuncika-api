'use client'

import { createContext, useContext, type ReactNode } from 'react'

const BrandContext = createContext('Car rental')

export function BrandProvider({ name, children }: { name: string; children: ReactNode }) {
  return <BrandContext.Provider value={name}>{children}</BrandContext.Provider>
}

export function useBrand(): string {
  return useContext(BrandContext)
}
