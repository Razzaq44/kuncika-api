import { formatDays } from '../lib/dates'
import { formatRupiah } from '../lib/money'
import type { Price, RentalType } from '../lib/rental'

type Props = { price: Price; dailyRate: number; driverDailyFee: number; rentalType: RentalType }

export function PriceSummary({ price, dailyRate, driverDailyFee, rentalType }: Props) {
  return (
    <div className="sum" aria-label="Price">
      <div className="sum-line">
        <span>
          {formatDays(price.days)} × {formatRupiah(dailyRate)}
        </span>
        <span>{formatRupiah(price.rentalSubtotal)}</span>
      </div>
      {rentalType === 'with_driver' && (
        <div className="sum-line">
          <span>
            Driver, {formatDays(price.days)} × {formatRupiah(driverDailyFee)}
          </span>
          <span>{formatRupiah(price.driverSubtotal)}</span>
        </div>
      )}
      <div className="sum-line sum-total">
        <span>Total</span>
        <span>{formatRupiah(price.total)}</span>
      </div>
    </div>
  )
}
