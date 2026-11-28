import type { Metadata } from 'next'
import { listCars } from '../src/api/queries'
import { parseCatalog } from '../src/lib/catalog'
import { siteName } from '../src/lib/site'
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
  const initial = await listCars(parseCatalog(params).query).catch(() => undefined)
  return <CatalogPage key={params.toString()} initial={initial} />
}
