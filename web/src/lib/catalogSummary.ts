import { listCars, type CarQuery, type CarSummary } from '../api/queries'
import { categories } from './catalog'

export type CatalogSummary = { total: number; fromPrice: number | null; categoryCounts: Record<string, number>; cheapest: CarSummary | null }

export async function loadCatalogSummary(query: CarQuery): Promise<CatalogSummary | undefined> {
  const { category: _selected, ...others } = query
  const one = { ...others, page: 1, per_page: 1 }
  try {
    const [cheapest, ...counts] = await Promise.all([
      listCars({ ...query, sort: 'price_asc', page: 1, per_page: 1 }),
      ...categories.map((category) => listCars({ ...one, category: category as CarQuery['category'] })),
    ])
    return {
      total: cheapest.meta.total,
      fromPrice: cheapest.data[0]?.daily_rate ?? null,
      cheapest: cheapest.data[0] ?? null,
      categoryCounts: Object.fromEntries(categories.map((category, index) => [category, counts[index].meta.total])),
    }
  } catch {
    return undefined
  }
}
