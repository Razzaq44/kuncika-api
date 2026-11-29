'use client'

import { useEffect, useRef, useState } from 'react'
import { Link, useLocation, useNavigate } from '~nav'
import { asApiError } from '../api/errors'
import { createBooking, resendVerification, type CarDetail, type Schemas } from '../api/queries'
import { useAuth } from '../auth/AuthContext'
import { daysBetween, formatShortDate, overlaps, validateRange } from '../lib/dates'
import { formatRupiah } from '../lib/money'
import { priceOf, rentalTypeLabel, type RentalType } from '../lib/rental'
import { useForm } from '../lib/useForm'
import { Alert } from './Alert'
import { Button } from './Button'
import { PriceSummary } from './PriceSummary'
import { TextField } from './TextField'

type Props = { car: CarDetail; unavailable: Schemas['UnavailableRange'][]; initial: { from: string; to: string } }

export function BookingPanel({ car, unavailable, initial }: Props) {
  const { user } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [resent, setResent] = useState<string | null>(null)
  const idempotencyKey = useRef(crypto.randomUUID())

  const form = useForm({ start: initial.from, end: initial.to, rental_type: 'self_drive' }, (values) => {
    const problems = validateRange({ start: values.start, end: values.end })
    if (!problems.start && !problems.end && overlaps({ start: values.start, end: values.end }, unavailable)) {
      return { ...problems, end: 'This car is not free for part of these dates. Choose other dates.' }
    }
    return problems
  })
  const { start, end, rental_type: rentalType } = form.values

  useEffect(() => {
    idempotencyKey.current = crypto.randomUUID()
  }, [start, end, rentalType])

  const problems = validateRange({ start, end })
  const ready = !problems.start && !problems.end
  const days = ready ? daysBetween(start, end) : 0
  const price = ready ? priceOf(days, car.daily_rate, car.driver_daily_fee, rentalType as RentalType) : null
  const unverified = user !== null && !user.email_verified
  const next = `${location.pathname}?${new URLSearchParams({ from: start, to: end }).toString()}`

  const submit = form.submit(async (values) => {
    setBusy(true)
    setFailure(null)
    try {
      const booking = await createBooking({ car_id: car.id, rental_type: values.rental_type as RentalType, start_date: values.start, end_date: values.end }, idempotencyKey.current)
      navigate(`/bookings/${booking.data.id}`)
    } catch (error) {
      const problem = asApiError(error)
      const fields: { start?: string; end?: string } = {}
      if (problem.fields.start_date) fields.start = problem.fields.start_date
      if (problem.fields.end_date) fields.end = problem.fields.end_date
      if (Object.keys(fields).length > 0) form.setServerErrors(fields)
      else setFailure(problem.message)
    } finally {
      setBusy(false)
    }
  })

  const resend = async () => {
    setResent(null)
    try {
      await resendVerification()
      setResent('We sent the link again. It can take a minute to arrive.')
    } catch (error) {
      setResent(asApiError(error).message)
    }
  }

  return (
    <form className="panel stack" onSubmit={submit} noValidate aria-labelledby="book-title">
      <h2 id="book-title">Book this car</h2>
      {unavailable.length > 0 && (
        <div>
          <p className="label">Not free on</p>
          <ul>
            {unavailable.map((range) => (
              <li key={`${range.start_date}-${range.end_date}`}>
                {formatShortDate(range.start_date)} to {formatShortDate(range.end_date)}
              </li>
            ))}
          </ul>
        </div>
      )}
      <p className="muted">All fields are required.</p>
      <div className="form-row form-row-2">
        <TextField label="Pickup date" type="date" autoComplete="off" {...form.bind('start')} />
        <TextField label="Return date" type="date" autoComplete="off" {...form.bind('end')} />
      </div>
      <fieldset className="fieldset field">
        <legend>Rental type</legend>
        {(['self_drive', 'with_driver'] as const).map((type) => (
          <label key={type} className="choice">
            <input type="radio" name="rental_type" value={type} checked={rentalType === type} onChange={() => form.setValue('rental_type', type)} />
            <span>
              {rentalTypeLabel[type]}
              {type === 'with_driver' && <span className="muted"> (+ {formatRupiah(car.driver_daily_fee)} per day)</span>}
            </span>
          </label>
        ))}
        {rentalType === 'with_driver' && <p className="hint">Your driver&apos;s name and phone number appear after you pay.</p>}
      </fieldset>

      {price ? (
        <div className="stack-small">
          <PriceSummary price={price} dailyRate={car.daily_rate} driverDailyFee={car.driver_daily_fee} rentalType={rentalType as RentalType} />
          <p className="muted">The return day is not charged.</p>
        </div>
      ) : (
        <p className="muted">Choose your dates to see the price.</p>
      )}

      {failure && <Alert kind="error">{failure}</Alert>}
      {unverified && (
        <Alert kind="warning" title="Verify your email first">
          <p>We sent a link to {user?.email} when you registered. Open it, then come back to book.</p>
          <button type="button" className="btn" onClick={resend}>
            Send the link again
          </button>
          {resent && <p role="status">{resent}</p>}
        </Alert>
      )}

      {user ? (
        <Button type="submit" className="btn btn-primary" busy={busy} disabled={unverified}>
          Book for these dates
        </Button>
      ) : (
        <Link className="btn btn-primary" to={`/login?next=${encodeURIComponent(next)}`}>
          Sign in to book
        </Link>
      )}
      <p className="muted">We hold the car while you pay. Nothing is charged until you pay.</p>
    </form>
  )
}
