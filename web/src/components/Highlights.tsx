import { Link } from '~nav'
import type { CarSummary } from '../api/queries'
import { formatRupiah } from '../lib/money'

type Props = { cheapest: CarSummary | null; search: string }

export function Highlights({ cheapest, search }: Props) {
  if (!cheapest) return null
  return (
    <ul className="tiles" aria-label="Highlights">
      <li>
        <Link className="tile" to={`/cars/${cheapest.slug}${search}`}>
          <div className="tile-photo">
            {cheapest.thumbnail_url ? <img className="photo" src={cheapest.thumbnail_url} alt="" width="160" height="120" loading="lazy" /> : <span>No photo yet</span>}
          </div>
          <div className="tile-body">
            <span className="tile-label">Lowest daily rate</span>
            <span className="tile-name">
              {cheapest.brand} {cheapest.model} {cheapest.year}
            </span>
            <span className="tile-price">{formatRupiah(cheapest.daily_rate)} / day</span>
          </div>
        </Link>
      </li>
    </ul>
  )
}
