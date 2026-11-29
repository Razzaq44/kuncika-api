import type { Metadata } from 'next'
import { getStorefront, listCars } from '../src/api/queries'
import { parseCatalog } from '../src/lib/catalog'
import { siteName } from '../src/lib/site'
import { loadCatalogSummary } from '../src/lib/catalogSummary'
import { toSearchParams } from '../src/lib/serverData'
import { CatalogPage } from '../src/views/CatalogPage'

type Props = { searchParams: Promise<Record<string, string | string[] | undefined>> }

export async function generateMetadata({ searchParams }: Props): Promise<Metadata> {
  const filtered = toSearchParams(await searchParams).size > 0
  return {
    title: { absolute: `Find a car · ${siteName}` },
    alternates: { canonical: '/' },
    robots: filtered ? { index: false, follow: true } : undefined,
  }
}

export default async function Page({ searchParams }: Props) {
  const params = toSearchParams(await searchParams)
  const { query } = parseCatalog(params)
  const [initial, summary, storefront] = await Promise.all([listCars(query).catch(() => undefined), loadCatalogSummary(query), getStorefront().catch(() => undefined)])
  return <CatalogPage key={params.toString()} initial={initial} summary={summary} banner={storefront?.data.banner} />
}
