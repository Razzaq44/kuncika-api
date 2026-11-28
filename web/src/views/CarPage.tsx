'use client'

import { Link, useParams, useSearchParams } from '~nav'
import { getAvailability, getCar } from '../api/queries'
import { BookingPanel } from '../components/BookingPanel'
import { Gallery } from '../components/Gallery'
import { ErrorState, LoadingState } from '../components/States'
import { addDays, today } from '../lib/dates'
import { categoryLabel, fuelLabel, transmissionLabel } from '../lib/labels'
import { formatRupiah } from '../lib/money'
import { useResource } from '../lib/useResource'
import { useTitle } from '../lib/useTitle'

const lookahead = 120

type Initial = Awaited<ReturnType<typeof getCar>>

export function CarPage({ initial }: { initial?: Initial }) {
  const { slug = '' } = useParams()
  const [params] = useSearchParams()
  const car = useResource((signal) => getCar(slug, signal), [slug], initial)
  const availability = useResource((signal) => getAvailability(slug, today(), addDays(today(), lookahead), signal), [slug])
  useTitle(car.state.status === 'ready' ? `${car.state.data.data.brand} ${car.state.data.data.model}` : 'Car')

  if (car.state.status === 'loading') return <LoadingState label="Loading the car" />
  if (car.state.status === 'error') {
    return (
      <div className="stack">
        <ErrorState title={car.state.error.status === 404 ? 'We could not find that car' : 'We could not load the car'} error={car.state.error} onRetry={car.state.error.status === 404 ? undefined : car.reload} />
        <p>
          <Link to="/">See all cars</Link>
        </p>
      </div>
    )
  }

  const item = car.state.data.data
  const unavailable = availability.state.status === 'ready' ? availability.state.data.data.unavailable : []
  return (
    <div className="stack-large">
      <p>
        <Link to={`/${params.toString() ? `?${params.toString()}` : ''}`}>Back to the cars</Link>
      </p>
      <div className="detail">
        <div className="stack">
          <div className="stack-small">
            <h1>
              {item.brand} {item.model} {item.year}
            </h1>
            <ul className="specs" aria-label="Specifications">
              <li>{categoryLabel[item.category]}</li>
              <li>{item.seats} seats</li>
              <li>{transmissionLabel[item.transmission]}</li>
              <li>{fuelLabel[item.fuel_type]}</li>
            </ul>
            <p className="price">{formatRupiah(item.daily_rate)} / day</p>
          </div>
          <Gallery car={item} />
          {item.description && <p className="measure">{item.description}</p>}
        </div>
        <div className="stack">
          {availability.state.status === 'error' && <p role="alert">We could not check which dates are taken, so the booking will be checked when you submit it.</p>}
          <BookingPanel key={item.id} car={item} unavailable={unavailable} initial={{ from: params.get('from') ?? '', to: params.get('to') ?? '' }} />
        </div>
      </div>
    </div>
  )
}
