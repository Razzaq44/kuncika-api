import { Link } from 'react-router-dom'
import type { CarSummary } from '../api/queries'
import { formatDays } from '../lib/dates'
import { formatRupiah } from '../lib/money'
import { categoryLabel, fuelLabel, transmissionLabel } from '../lib/labels'

type Props = { car: CarSummary; days: number | null; search: string }

export function CarCard({ car, days, search }: Props) {
  const title = `${car.brand} ${car.model} ${car.year}`
  return (
    <li className="car-card">
      <Link className="car-card-link" to={`/cars/${car.slug}${search}`}>
        {car.thumbnail_url ? <img className="photo" src={car.thumbnail_url} alt="" width="640" height="480" loading="lazy" /> : <div className="photo-empty">No photo yet</div>}
        <div className="car-card-body">
          <h2>{title}</h2>
          <ul className="specs" aria-label="Specifications">
            <li>{categoryLabel[car.category]}</li>
            <li>{car.seats} seats</li>
            <li>{transmissionLabel[car.transmission]}</li>
            <li>{fuelLabel[car.fuel_type]}</li>
          </ul>
          <p className="price">{formatRupiah(car.daily_rate)} / day</p>
          {days !== null && (
            <p className="muted">
              {formatRupiah(car.daily_rate * days)} for {formatDays(days)}
            </p>
          )}
        </div>
      </Link>
    </li>
  )
}
