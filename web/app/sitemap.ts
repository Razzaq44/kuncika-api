import type { MetadataRoute } from 'next'
import { listCars } from '../src/api/queries'
import { siteUrl } from '../src/lib/site'

export const dynamic = 'force-dynamic'

export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const entries: MetadataRoute.Sitemap = [{ url: `${siteUrl}/` }]
  try {
    for (let page = 1; page <= 50; page++) {
      const result = await listCars({ page, per_page: 100 })
      entries.push(...result.data.map((car) => ({ url: `${siteUrl}/cars/${car.slug}` })))
      if (page * result.meta.per_page >= result.meta.total) break
    }
  } catch {
    return entries
  }
  return entries
}
