import type { Metadata } from 'next'
import { notFound } from 'next/navigation'
import { categoryLabel, fuelLabel, transmissionLabel } from '../../../src/lib/labels'
import { formatRupiah } from '../../../src/lib/money'
import { loadCar } from '../../../src/lib/serverData'
import { siteName, siteUrl } from '../../../src/lib/site'
import { CarPage } from '../../../src/views/CarPage'

type Props = { params: Promise<{ slug: string }> }

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { slug } = await params
  const result = await loadCar(slug)
  if (!result.car) return { title: 'Car', robots: { index: false } }
  const car = result.car
  const name = `${car.brand} ${car.model} ${car.year}`
  const description = car.description?.slice(0, 160) || `${name}: ${categoryLabel[car.category]}, ${car.seats} seats, ${transmissionLabel[car.transmission]}, from ${formatRupiah(car.daily_rate)} a day.`
  const photo = [...car.photos].sort((a, b) => a.position - b.position)[0]
  return {
    title: name,
    description,
    alternates: { canonical: `/cars/${slug}` },
    openGraph: { title: name, description, type: 'website', url: `/cars/${slug}`, images: photo ? [{ url: photo.url }] : undefined },
  }
}

export default async function Page({ params }: Props) {
  const { slug } = await params
  const result = await loadCar(slug)
  if (result.missing) notFound()
  const car = result.car
  const data = car && {
    '@context': 'https://schema.org',
    '@type': 'Product',
    name: `${car.brand} ${car.model} ${car.year}`,
    brand: { '@type': 'Brand', name: car.brand },
    description: car.description ?? undefined,
    image: car.photos.map((photo) => photo.url),
    category: categoryLabel[car.category],
    additionalProperty: [
      { '@type': 'PropertyValue', name: 'Seats', value: car.seats },
      { '@type': 'PropertyValue', name: 'Transmission', value: transmissionLabel[car.transmission] },
      { '@type': 'PropertyValue', name: 'Fuel', value: fuelLabel[car.fuel_type] },
    ],
    offers: {
      '@type': 'Offer',
      url: `${siteUrl}/cars/${slug}`,
      priceCurrency: 'IDR',
      price: car.daily_rate,
      priceSpecification: { '@type': 'UnitPriceSpecification', price: car.daily_rate, priceCurrency: 'IDR', unitCode: 'DAY' },
      seller: { '@type': 'Organization', name: siteName },
    },
  }
  return (
    <>
      {data && <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: JSON.stringify(data).replace(/</g, '\\u003c') }} />}
      <CarPage initial={car ? { data: car } : undefined} />
    </>
  )
}
