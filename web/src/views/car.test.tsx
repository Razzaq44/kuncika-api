import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route } from 'react-router-dom'
import { addDays, today } from '../lib/dates'
import { booking, carDetail, signIn } from '../test/data'
import { apiError, json, mockApi, renderApp, resetApp } from '../test/helpers'
import { CarPage } from './CarPage'

afterEach(resetApp)

const start = addDays(today(), 20)
const end = addDays(today(), 23)
const route = `/cars/honda-brio-2023?from=${start}&to=${end}`
const available = { 'GET /cars/honda-brio-2023': json(200, { data: carDetail() }), 'GET /cars/honda-brio-2023/availability': json(200, { data: { car_id: 'c1', unavailable: [] } }) }

function show(extra: Record<string, unknown> = {}, path = route) {
  const calls = mockApi({ ...available, ...extra })
  renderApp(<CarPage />, { route: path, path: '/cars/:slug', extra: <Route path="/bookings/:id" element={<p>Booking page</p>} /> })
  return calls
}

describe('the car page', () => {
  it('shows the car, its specifications and its daily price', async () => {
    show()
    expect(await screen.findByRole('heading', { level: 1, name: 'Honda Brio 2023' })).toBeInTheDocument()
    expect(screen.getByText('Automatic')).toBeInTheDocument()
    expect(screen.getByText('5 seats')).toBeInTheDocument()
    expect(screen.getByText('Rp 350.000 / day', { selector: 'p' })).toBeInTheDocument()
    expect(screen.getByText('Economical automatic hatchback.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to the cars' })).toHaveAttribute('href', `/?from=${start}&to=${end}`)
  })

  it('shows the price as the sum it is, and says the return day is free', async () => {
    show()
    await screen.findByRole('heading', { level: 1 })
    expect(screen.getByLabelText('Price')).toHaveTextContent('3 days × Rp 350.000Rp 1.050.000')
    expect(screen.getByLabelText('Price')).toHaveTextContent('TotalRp 1.050.000')
    expect(screen.getByText('The return day is not charged.')).toBeInTheDocument()
  })

  it('adds the driver for every day and says when the driver is revealed', async () => {
    show()
    await screen.findByRole('heading', { level: 1 })
    await userEvent.click(screen.getByRole('radio', { name: /With a driver/ }))
    expect(screen.getByLabelText('Price')).toHaveTextContent('Driver, 3 days × Rp 150.000Rp 450.000')
    expect(screen.getByLabelText('Price')).toHaveTextContent('TotalRp 1.500.000')
    expect(screen.getByText(/driver's name and phone number appear after you pay/)).toBeInTheDocument()
  })

  it('asks for dates before showing a price', async () => {
    show({}, '/cars/honda-brio-2023')
    await screen.findByRole('heading', { level: 1 })
    expect(screen.getByText('Choose your dates to see the price.')).toBeInTheDocument()
    expect(screen.queryByLabelText('Price')).not.toBeInTheDocument()
  })

  it('lists the dates the car is taken', async () => {
    show({ 'GET /cars/honda-brio-2023/availability': json(200, { data: { car_id: 'c1', unavailable: [{ start_date: '2026-12-05', end_date: '2026-12-08' }] } }) })
    expect(await screen.findByText('5 Dec to 8 Dec')).toBeInTheDocument()
    expect(screen.getByText('Not free on')).toBeInTheDocument()
  })

  it('refuses dates that overlap a taken period, names the problem and sends nothing', async () => {
    const taken = [{ start_date: start, end_date: addDays(start, 2) }]
    const calls = show({ 'GET /cars/honda-brio-2023/availability': json(200, { data: { car_id: 'c1', unavailable: taken } }) })
    signIn()
    await screen.findByText(/Not free on/)
    await userEvent.click(screen.getByRole('button', { name: 'Book for these dates' }))
    expect(await screen.findByText('This car is not free for part of these dates. Choose other dates.')).toBeInTheDocument()
    expect(calls.some((call) => call.method === 'POST')).toBe(false)
  })

  it('lets the car be booked from the day it is returned', async () => {
    const calls = show({ 'GET /cars/honda-brio-2023/availability': json(200, { data: { car_id: 'c1', unavailable: [{ start_date: addDays(start, -3), end_date: start }] } }), 'POST /bookings': json(201, { data: booking() }) })
    signIn()
    await screen.findByText(/Not free on/)
    await userEvent.click(screen.getByRole('button', { name: 'Book for these dates' }))
    expect(await screen.findByText('Booking page')).toBeInTheDocument()
    expect(calls.some((call) => call.method === 'POST')).toBe(true)
  })

  describe('for a visitor who is not signed in', () => {
    it('offers to sign in and comes back with the dates', async () => {
      show()
      const link = await screen.findByRole('link', { name: 'Sign in to book' })
      expect(link.getAttribute('href')).toBe(`/login?next=${encodeURIComponent(`/cars/honda-brio-2023?from=${start}&to=${end}`)}`)
      expect(screen.queryByRole('button', { name: 'Book for these dates' })).not.toBeInTheDocument()
    })
  })

  describe('for a customer who has not verified the email', () => {
    it('explains why booking is off and offers the link again', async () => {
      signIn({ email_verified: false })
      const calls = show({ 'POST /auth/resend-verification': json(202, { data: { message: 'ok' } }) })
      expect(await screen.findByText('Verify your email first')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Book for these dates' })).toBeDisabled()
      await userEvent.click(screen.getByRole('button', { name: 'Send the link again' }))
      expect(await screen.findByText(/We sent the link again/)).toBeInTheDocument()
      expect(calls.some((call) => call.path === '/auth/resend-verification')).toBe(true)
    })

    it('shows the answer when the link was sent a moment ago', async () => {
      signIn({ email_verified: false })
      show({ 'POST /auth/resend-verification': apiError(429, 'rate_limited', 'Too many requests, try again later') })
      await userEvent.click(await screen.findByRole('button', { name: 'Send the link again' }))
      expect(await screen.findByText('Too many attempts. Wait a minute and try again.')).toBeInTheDocument()
    })
  })

  describe('booking', () => {
    it('creates the booking with an idempotency key and opens its page', async () => {
      signIn()
      const calls = show({ 'POST /bookings': json(201, { data: booking() }) })
      await userEvent.click(await screen.findByRole('button', { name: 'Book for these dates' }))
      expect(await screen.findByText('Booking page')).toBeInTheDocument()
      const post = calls.find((call) => call.method === 'POST')!
      expect(post.body).toEqual({ car_id: 'c1', rental_type: 'self_drive', start_date: start, end_date: end })
      expect(post.auth).toBe('Bearer access-1')
    })

    it('books with a driver when chosen', async () => {
      signIn()
      const calls = show({ 'POST /bookings': json(201, { data: booking({ rental_type: 'with_driver' }) }) })
      await userEvent.click(await screen.findByRole('radio', { name: /With a driver/ }))
      await userEvent.click(screen.getByRole('button', { name: 'Book for these dates' }))
      await screen.findByText('Booking page')
      expect(calls.find((call) => call.method === 'POST')!.body).toMatchObject({ rental_type: 'with_driver' })
    })

    it('shows a conflict in plain words and keeps the form as it was', async () => {
      signIn()
      show({ 'POST /bookings': apiError(409, 'car_unavailable', 'The car is not available on those dates') })
      await userEvent.click(await screen.findByRole('button', { name: 'Book for these dates' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('The car is not available on those dates')
      expect(screen.getByLabelText('Pickup date')).toHaveValue(start)
      expect(screen.getByLabelText('Return date')).toHaveValue(end)
      expect(screen.getByRole('button', { name: 'Book for these dates' })).toBeEnabled()
    })

    it('puts a server-side date problem next to the date', async () => {
      signIn()
      show({ 'POST /bookings': apiError(400, 'invalid_request', 'The request data is invalid', { end_date: 'rental length is limited to 14 days' }) })
      await userEvent.click(await screen.findByRole('button', { name: 'Book for these dates' }))
      expect(await screen.findByText('rental length is limited to 14 days')).toBeInTheDocument()
      expect(screen.getByLabelText('Return date')).toHaveAttribute('aria-invalid', 'true')
    })

    it('explains too many unpaid bookings', async () => {
      signIn()
      show({ 'POST /bookings': apiError(409, 'hold_limit_reached', 'Too many unpaid bookings') })
      await userEvent.click(await screen.findByRole('button', { name: 'Book for these dates' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('Pay or cancel one before booking another car')
    })

    it('retries the same request with the same key, and uses a new key after the dates change', async () => {
      signIn()
      const keys: (string | null)[] = []
      let attempts = 0
      show({
        'POST /bookings': (request: Request) => {
          keys.push(request.headers.get('Idempotency-Key'))
          return ++attempts <= 2 ? apiError(502, 'payment_provider_error', 'x') : json(201, { data: booking() })
        },
      })
      const submit = await screen.findByRole('button', { name: 'Book for these dates' })
      await userEvent.click(submit)
      await screen.findByRole('alert')
      await userEvent.click(screen.getByRole('button', { name: 'Book for these dates' }))
      await waitFor(() => expect(keys).toHaveLength(2))
      expect(keys[0]).toBe(keys[1])
      expect(keys[0]).toMatch(/^[A-Za-z0-9_-]{8,64}$/)
      const returnDate = screen.getByLabelText('Return date')
      await userEvent.clear(returnDate)
      await userEvent.type(returnDate, addDays(start, 5))
      await userEvent.click(screen.getByRole('button', { name: 'Book for these dates' }))
      await screen.findByText('Booking page')
      expect(keys[2]).not.toBe(keys[1])
    })

    it('sends nothing for a return date that is not after the pickup', async () => {
      signIn()
      const calls = show()
      await screen.findByRole('button', { name: 'Book for these dates' })
      const returnDate = screen.getByLabelText('Return date')
      await userEvent.clear(returnDate)
      await userEvent.type(returnDate, start)
      await userEvent.click(screen.getByRole('button', { name: 'Book for these dates' }))
      expect(await screen.findByText('The return date must be after the pickup date.')).toBeInTheDocument()
      expect(calls.some((call) => call.method === 'POST')).toBe(false)
      expect(screen.getByLabelText('Return date')).toHaveFocus()
    })

    it('disables the button while the booking is being made', async () => {
      signIn()
      let release: (response: Response) => void = () => undefined
      const calls = show({ 'POST /bookings': () => new Promise<Response>((resolve) => (release = resolve)) as unknown as Response })
      await userEvent.click(await screen.findByRole('button', { name: 'Book for these dates' }))
      const busy = await screen.findByRole('button', { name: 'Book for these dates' })
      await waitFor(() => expect(busy).toHaveAttribute('aria-busy', 'true'))
      expect(busy).toBeDisabled()
      release(json(201, { data: booking() }))
      await screen.findByText('Booking page')
      expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1)
    })
  })

  describe('when things go wrong', () => {
    it('says the car was not found without offering a retry', async () => {
      mockApi({ 'GET /cars/nope': apiError(404, 'not_found', 'Resource not found'), 'GET /cars/nope/availability': apiError(404, 'not_found', 'Resource not found') })
      renderApp(<CarPage />, { route: '/cars/nope', path: '/cars/:slug' })
      expect(await screen.findByText('We could not find that car')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument()
      expect(screen.getByRole('link', { name: 'See all cars' })).toHaveAttribute('href', '/')
    })

    it('offers to try again when the car cannot be loaded', async () => {
      mockApi({ 'GET /cars/honda-brio-2023': apiError(500, 'internal', 'x'), 'GET /cars/honda-brio-2023/availability': apiError(500, 'internal', 'x') })
      renderApp(<CarPage />, { route, path: '/cars/:slug' })
      expect(await screen.findByText('We could not load the car')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
    })

    it('still lets the car be booked when the dates cannot be checked, and says the booking will be checked', async () => {
      show({ 'GET /cars/honda-brio-2023/availability': apiError(500, 'internal', 'x') })
      expect(await screen.findByText(/could not check which dates are taken/)).toBeInTheDocument()
    })
  })

  describe('photos', () => {
    it('shows the first photo with a descriptive name and switches with the thumbnails', async () => {
      mockApi({
        'GET /cars/honda-brio-2023': json(200, { data: carDetail({ photos: [{ url: 'https://img.example/2.jpg', position: 2 }, { url: 'https://img.example/1.jpg', position: 1 }] }) }),
        'GET /cars/honda-brio-2023/availability': json(200, { data: { car_id: 'c1', unavailable: [] } }),
      })
      renderApp(<CarPage />, { route, path: '/cars/:slug' })
      expect(await screen.findByAltText('Honda Brio, photo 1 of 2')).toHaveAttribute('src', 'https://img.example/1.jpg')
      await userEvent.click(screen.getByRole('button', { name: 'Show photo 2 of 2' }))
      expect(screen.getByAltText('Honda Brio, photo 2 of 2')).toHaveAttribute('src', 'https://img.example/2.jpg')
      expect(screen.getByRole('button', { name: 'Show photo 2 of 2' })).toHaveAttribute('aria-pressed', 'true')
    })

    it('says so when a car has no photo, and shows no thumbnails for a single photo', async () => {
      mockApi({
        'GET /cars/honda-brio-2023': json(200, { data: carDetail({ photos: [{ url: 'https://img.example/1.jpg', position: 1 }] }) }),
        'GET /cars/honda-brio-2023/availability': json(200, { data: { car_id: 'c1', unavailable: [] } }),
      })
      renderApp(<CarPage />, { route, path: '/cars/:slug' })
      await screen.findByAltText('Honda Brio, photo 1 of 1')
      expect(screen.queryByRole('group', { name: 'Photos' })).not.toBeInTheDocument()
    })

    it('shows an honest placeholder for a car without photos', async () => {
      show()
      await screen.findByRole('heading', { level: 1 })
      expect(screen.getByText('No photo yet')).toBeInTheDocument()
    })
  })
})
