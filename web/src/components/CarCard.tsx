import { Link } from '~nav'
import type { CarSummary } from '../api/queries'
import { formatDays } from '../lib/dates'
import { formatRupiah } from '../lib/money'
import { Specs } from './Specs'

type Props = { car: CarSummary; days: number | null; search: string }

export function CarCard({ car, days, search }: Props) {
  const title = `${car.brand} ${car.model} ${car.year}`
  return (
    <li className="car-card">
      <Link className="car-card-link" to={`/cars/${car.slug}${search}`}>
        <div className="car-photo">
          {car.thumbnail_url ? <img className="photo" src={car.thumbnail_url} alt="" width="640" height="480" loading="lazy" /> : <div className="photo-empty">No photo yet</div>}
        </div>
        <div className="car-card-body">
          <h2>{title}</h2>
          <Specs car={car} />
        </div>
        <div className="car-card-aside">
          <div>
            <p className="price-day">{formatRupiah(car.daily_rate)} / day</p>
            {days !== null && (
              <p className="muted">
                {formatRupiah(car.daily_rate * days)} for {formatDays(days)}
              </p>
            )}
          </div>
          <span className="btn">View car</span>
        </div>
      </Link>
    </li>
  )
}
