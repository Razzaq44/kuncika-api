'use client'

import { Link, useSearchParams } from '~nav'
import { listBookings, type BookingQuery } from '../api/queries'
import { Pager } from '../components/Pager'
import { SelectField } from '../components/TextField'
import { EmptyState, ErrorState, LoadingState } from '../components/States'
import { StatusLabel, statusText } from '../components/StatusLabel'
import { formatClock, formatDate, formatDays } from '../lib/dates'
import { formatRupiah } from '../lib/money'
import { useResource } from '../lib/useResource'
import { useTitle } from '../lib/useTitle'

const perPage = 10
const statuses = Object.keys(statusText)

export function BookingsPage() {
  useTitle('My bookings')
  const [params, setParams] = useSearchParams()
  const status = statuses.includes(params.get('status') ?? '') ? params.get('status')! : ''
  const page = Math.max(1, Number(params.get('page')) || 1)
  const query: BookingQuery = { ...(status ? { status: status as BookingQuery['status'] } : {}), page, per_page: perPage }
  const { state, reload } = useResource((signal) => listBookings(query, signal), [params.toString()])

  const change = (name: string, value: string) => {
    const next = new URLSearchParams(params)
    if (value) next.set(name, value)
    else next.delete(name)
    if (name !== 'page') next.delete('page')
    setParams(next)
  }

  return (
    <div className="stack-large">
      <h1>My bookings</h1>
      <div className="form-narrow">
        <SelectField
          label="Show"
          name="status"
          value={status}
          options={[{ value: '', label: 'All bookings' }, ...statuses.map((value) => ({ value, label: statusText[value as keyof typeof statusText] }))]}
          onChange={(value) => change('status', value)}
        />
      </div>
      {state.status === 'loading' && <LoadingState label="Loading your bookings" />}
      {state.status === 'error' && <ErrorState title="We could not load your bookings" error={state.error} onRetry={reload} />}
      {state.status === 'ready' && state.data.data.length === 0 && (
        <EmptyState
          title={status ? 'No bookings with this status' : 'You have no bookings yet'}
          action={
            status ? (
              <button type="button" className="btn" onClick={() => change('status', '')}>
                Show all bookings
              </button>
            ) : (
              <Link className="btn btn-primary" to="/">
                Find a car
              </Link>
            )
          }
        >
          {status ? 'Choose another status to see the rest.' : 'When you book a car, it appears here with its payment and pickup details.'}
        </EmptyState>
      )}
      {state.status === 'ready' && state.data.data.length > 0 && (
        <div className="stack">
          <ul className="booking-list">
            {state.data.data.map((booking) => (
              <li key={booking.id} className="booking-row">
                <div className="slip">
                  <span className="mono">{booking.code}</span>
                  <span>
                    {formatDate(booking.start_date)} to {formatDate(booking.end_date)} · {formatDays(booking.days)}
                  </span>
                </div>
                <h2>
                  {booking.car.brand} {booking.car.model}
                </h2>
                <div className="row">
                  <StatusLabel status={booking.status} />
                  <span>{formatRupiah(booking.total_amount)}</span>
                </div>
                {booking.status === 'held' && booking.hold_expires_at && <p>Pay before {formatClock(booking.hold_expires_at)} or the car is released.</p>}
                <p>
                  <Link className="btn" to={`/bookings/${booking.id}`} aria-label={`View booking ${booking.code}`}>
                    View booking
                  </Link>
                </p>
              </li>
            ))}
          </ul>
          <Pager page={state.data.meta.page} perPage={state.data.meta.per_page} total={state.data.meta.total} onPage={(next) => change('page', next > 1 ? String(next) : '')} />
        </div>
      )}
    </div>
  )
}
