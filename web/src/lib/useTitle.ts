import { useEffect } from 'react'
import { brandName } from './brand'

export function useTitle(title: string): void {
  useEffect(() => {
    document.title = `${title} · ${brandName}`
  }, [title])
}
