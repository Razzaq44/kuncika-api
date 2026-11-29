'use client'

import { useEffect, useState } from 'react'
import { Link, useParams } from '~nav'
import { asApiError } from '../api/errors'
import { cancelBooking, getBooking, payBooking, type BookingDetail } from '../api/queries'
import { Alert } from '../components/Alert'
import { Button } from '../components/Button'
import { ConfirmDialog } from '../components/ConfirmDialog'
import { HoldClock } from '../components/HoldClock'
import { PriceSummary } from '../components/PriceSummary'
import { ErrorState, LoadingState } from '../components/States'
import { StatusLabel, statusText } from '../components/StatusLabel'
import { formatDate, formatDateTime, formatDays } from '../lib/dates'
import { formatRupiah } from '../lib/money'
import { priceOf } from '../lib/rental'
import { rentalTypeLabel } from '../lib/rental'
import { useResource } from '../lib/useResource'
import { useTitle } from '../lib/useTitle'

const paymentText = { pending: 'Not paid yet', paid: 'Paid', failed: 'Failed', expired: 'Expired', refunded: 'Refunded' } as const

export function BookingPage() {
  const { id = '' } = useParams()
  const { state, reload, refresh } = useResource((signal) => getBooking(id, signal), [id])
  useTitle(state.status === 'ready' ? `Booking ${state.data.data.code}` : 'Booking')

  const held = state.status === 'ready' && state.data.data.status === 'held'
  useEffect(() => {
    if (!held) return
    const timer = setInterval(refresh, 5000)
    return () => clearInterval(timer)
  }, [held, refresh])

  if (state.status === 'loading') return <LoadingState label="Loading your booking" />
  if (state.status === 'error') {
    return (
      <div className="stack">
        <ErrorState title={state.error.status === 404 ? 'We could not find that booking' : 'We could not load the booking'} error={state.error} onRetry={state.error.status === 404 ? undefined : reload} />
        <p>
          <Link to="/bookings">Back to my bookings</Link>
        </p>
      </div>
    )
  }
  return <BookingDetailView booking={state.data.data} refresh={refresh} />
}

function BookingDetailView({ booking, refresh }: { booking: BookingDetail; refresh: () => void }) {
  const [working, setWorking] = useState<'pay' | 'cancel' | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [confirming, setConfirming] = useState(false)
  const [outcome, setOutcome] = useState<string | null>(null)
  const paid = booking.payment?.status === 'paid'
  const price = priceOf(booking.days, booking.daily_rate, booking.driver_daily_fee, booking.rental_type)
  const cancellable = booking.status === 'held' || booking.status === 'confirmed'

  const pay = async () => {
    setWorking('pay')
    setFailure(null)
    try {
      const result = await payBooking(booking.id)
      window.location.assign(result.data.redirect_url)
    } catch (error) {
      setFailure(asApiError(error).message)
      setWorking(null)
      refresh()
    }
  }

  const cancel = async () => {
    setWorking('cancel')
    setFailure(null)
    try {
      const result = await cancelBooking(booking.id)
      const refund = result.data.refund_amount
      if (!paid) setOutcome('The booking is cancelled. Nothing was charged.')
      else if (refund > 0) setOutcome(`The booking is cancelled. Your refund is ${formatRupiah(refund)}. Our team will process it.`)
      else setOutcome('The booking is cancelled. No refund applies this close to the pickup date.')
      setConfirming(false)
      refresh()
    } catch (error) {
      setFailure(asApiError(error).message)
      setConfirming(false)
    } finally {
      setWorking(null)
    }
  }

  return (
    <div className="stack-large">
      <p>
        <Link to="/bookings">Back to my bookings</Link>
      </p>
      <div className="stack">
        <div className="slip">
          <span className="mono">{booking.code}</span>
          <span>
            Pickup {formatDate(booking.start_date)} · Return {formatDate(booking.end_date)}
          </span>
        </div>
        <h1>
          {booking.car.brand} {booking.car.model}
        </h1>
        <p>
          <StatusLabel status={booking.status} />
        </p>
      </div>

      {outcome && <Alert kind="success">{outcome}</Alert>}
      {failure && <Alert kind="error">{failure}</Alert>}

      {booking.status === 'held' && booking.hold_expires_at && (
        <div className="panel stack">
          <h2>Pay to keep this car</h2>
          <HoldClock until={booking.hold_expires_at} onExpire={refresh} />
          <p className="muted">After the time above the car is released to other customers.</p>
          <div>
            <Button type="button" className="btn btn-primary" onClick={pay} busy={working === 'pay'} disabled={working !== null}>
              Pay {formatRupiah(booking.total_amount)}
            </Button>
          </div>
        </div>
      )}
      {booking.status === 'confirmed' && <Alert kind="success" title="Payment received">Your car is booked. Bring your booking code {booking.code} when you pick it up.</Alert>}
      {(booking.status === 'cancelled' || booking.status === 'expired') && !outcome && (
        <Alert kind="warning" title={statusText[booking.status]}>
          {booking.status === 'expired' ? 'The payment window ended, so the car was released.' : 'This booking was cancelled.'}
        </Alert>
      )}

      <section className="stack" aria-labelledby="details">
        <h2 id="details">Details</h2>
        <dl className="facts">
          <div>
            <dt>Rental</dt>
            <dd>
              {rentalTypeLabel[booking.rental_type]}, {formatDays(booking.days)}
            </dd>
          </div>
          <div>
            <dt>Payment</dt>
            <dd>
              {booking.payment ? paymentText[booking.payment.status] : 'No payment started'}
              {booking.payment && booking.payment.refund_amount > 0 && ` · refund ${formatRupiah(booking.payment.refund_amount)}`}
            </dd>
          </div>
          {booking.driver && (
            <div>
              <dt>Your driver</dt>
              <dd>
                {booking.driver.full_name}, {booking.driver.phone}
              </dd>
            </div>
          )}
        </dl>
        <div className="panel">
          <PriceSummary price={price} dailyRate={booking.daily_rate} driverDailyFee={booking.driver_daily_fee} rentalType={booking.rental_type} />
        </div>
      </section>

      {booking.events.length > 0 && (
        <section className="stack-small" aria-labelledby="history">
          <h2 id="history">History</h2>
          <ul>
            {booking.events.map((event) => (
              <li key={`${event.created_at}-${event.to_status}`}>
                {formatDateTime(event.created_at)} · {event.to_status in statusText ? statusText[event.to_status as keyof typeof statusText] : event.to_status}
                {event.note ? ` · ${event.note}` : ''}
              </li>
            ))}
          </ul>
        </section>
      )}

      {cancellable && (
        <div>
          <button type="button" className="btn btn-danger" onClick={() => setConfirming(true)} disabled={working !== null}>
            Cancel this booking
          </button>
        </div>
      )}
      <ConfirmDialog open={confirming} title={`Cancel booking ${booking.code}?`} confirmLabel="Cancel the booking" keepLabel="Keep the booking" busy={working === 'cancel'} onConfirm={cancel} onClose={() => !working && setConfirming(false)}>
        {paid
          ? 'You have paid for this booking. Your refund depends on how many days are left before pickup, and we show the amount as soon as you cancel.'
          : 'You have not paid yet, so nothing is charged. The car is released for other customers.'}
      </ConfirmDialog>
    </div>
  )
}
