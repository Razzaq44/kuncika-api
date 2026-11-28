import { useEffect } from 'react'
import { useBrand } from './BrandContext'

export function useTitle(title: string): void {
  const brandName = useBrand()
  useEffect(() => {
    document.title = `${title} · ${brandName}`
  }, [title, brandName])
}
