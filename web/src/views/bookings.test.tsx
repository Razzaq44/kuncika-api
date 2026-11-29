import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { AuthProvider } from '../auth/AuthContext'
import { RequireAuth } from '../auth/RequireAuth'
import { getSession } from '../api/session'
import { booking, list, signIn } from '../test/data'
import { apiError, json, mockApi, renderApp, resetApp } from '../test/helpers'
import { BookingPage } from './BookingPage'
import { BookingsPage } from './BookingsPage'

afterEach(() => {
  vi.useRealTimers()
  resetApp()
})

describe('my bookings', () => {
  it('lists each booking with its code, dates, status, total and a link', async () => {
    signIn()
    mockApi({ 'GET /bookings': list([booking(), booking({ id: 'b2', code: 'RC-20261101-XXXXXX', status: 'confirmed', hold_expires_at: null, start_date: '2026-11-10', end_date: '2026-11-12', days: 2, total_amount: 700000 })]) })
    renderApp(<BookingsPage />)
    const rows = await screen.findAllByRole('listitem')
    expect(rows).toHaveLength(2)
    expect(within(rows[0]).getByText('RC-20261128-ABMLHR')).toBeInTheDocument()
    expect(within(rows[0]).getByText(/20 Dec 2026 to 23 Dec 2026 · 3 days/)).toBeInTheDocument()
    expect(within(rows[0]).getByText('Waiting for payment')).toBeInTheDocument()
    expect(within(rows[0]).getByText(/^Pay before \d\d:\d\d WIB or the car is released\.$/)).toBeInTheDocument()
    expect(within(rows[0]).getByRole('link', { name: 'View booking RC-20261128-ABMLHR' })).toHaveAttribute('href', '/bookings/b1')
    expect(within(rows[1]).getByText('Confirmed')).toBeInTheDocument()
    expect(within(rows[1]).queryByText(/Pay before/)).not.toBeInTheDocument()
    expect(within(rows[1]).getByText('Rp 700.000')).toBeInTheDocument()
  })

  it('sends the chosen status and page to the API', async () => {
    signIn()
    const calls = mockApi({ 'GET /bookings': list([booking()], { total: 25, per_page: 10 }) })
    renderApp(<BookingsPage />, { route: '/bookings?status=confirmed&page=2' })
    await screen.findByText('RC-20261128-ABMLHR')
    expect(calls[0].search).toContain('status=confirmed')
    expect(calls[0].search).toContain('page=2')
    expect(screen.getByLabelText('Show')).toHaveValue('confirmed')
  })

  it('filters by status and goes back to the first page', async () => {
    signIn()
    const calls = mockApi({ 'GET /bookings': list([booking()], { total: 25, per_page: 10 }) })
    renderApp(<BookingsPage />, { route: '/bookings?page=2' })
    await screen.findByText('RC-20261128-ABMLHR')
    await userEvent.selectOptions(screen.getByLabelText('Show'), 'cancelled')
    await waitFor(() => expect(calls.at(-1)?.search).toContain('status=cancelled'))
    expect(calls.at(-1)?.search).not.toContain('page=2')
  })

  it('invites a new customer to find a car', async () => {
    signIn()
    mockApi({ 'GET /bookings': list([]) })
    renderApp(<BookingsPage />)
    expect(await screen.findByRole('heading', { name: 'You have no bookings yet' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Find a car' })).toHaveAttribute('href', '/')
  })

  it('says when a status has no bookings and offers to show them all', async () => {
    signIn()
    mockApi({ 'GET /bookings': list([]) })
    renderApp(<BookingsPage />, { route: '/bookings?status=expired' })
    expect(await screen.findByRole('heading', { name: 'No bookings with this status' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show all bookings' }))
    await waitFor(() => expect(screen.getByLabelText('Show')).toHaveValue(''))
  })

  it('shows what failed and offers to try again', async () => {
    signIn()
    mockApi({ 'GET /bookings': apiError(500, 'internal', 'x') })
    renderApp(<BookingsPage />)
    expect(await screen.findByText('We could not load your bookings')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
  })
})

function renderProtected(route: string) {
  return render(
    <MemoryRouter initialEntries={[route]}>
      <AuthProvider>
        <Routes>
          <Route
            path="/bookings"
            element={
              <RequireAuth>
                <BookingsPage />
              </RequireAuth>
            }
          />
          <Route path="/login" element={<LoginProbe />} />
        </Routes>
      </AuthProvider>
    </MemoryRouter>,
  )
}

function LoginProbe() {
  const location = useLocation()
  return <p>Sign-in page {location.search}</p>
}

describe('protected pages', () => {
  it('send a visitor who is not signed in to the sign-in page and remember where they were going', async () => {
    mockApi({})
    renderProtected('/bookings?status=held')
    expect(await screen.findByText(/Sign-in page/)).toHaveTextContent('?next=%2Fbookings%3Fstatus%3Dheld')
  })

  it('restore a session from the stored refresh token before deciding', async () => {
    localStorage.setItem('rentcar.refresh', 'stored')
    const calls = mockApi({ 'POST /auth/refresh': json(200, { data: { access_token: 'fresh', refresh_token: 'rotated', expires_in: 900, user: { id: 'u1', email: 'b@x.id', full_name: 'B', phone: null, role: 'customer', email_verified: true } } }), 'GET /bookings': list([]) })
    renderProtected('/bookings')
    expect(screen.getByRole('status')).toHaveTextContent('Checking your session')
    expect(await screen.findByRole('heading', { name: 'You have no bookings yet' })).toBeInTheDocument()
    expect(calls.some((call) => call.path === '/auth/refresh')).toBe(true)
    expect(getSession().accessToken).toBe('fresh')
    expect(localStorage.getItem('rentcar.refresh')).toBe('rotated')
  })

  it('send the visitor to sign-in when the stored token no longer works', async () => {
    localStorage.setItem('rentcar.refresh', 'stale')
    mockApi({ 'POST /auth/refresh': apiError(401, 'unauthorized', 'Invalid or expired token') })
    renderProtected('/bookings')
    expect(await screen.findByText(/Sign-in page/)).toBeInTheDocument()
    expect(localStorage.getItem('rentcar.refresh')).toBeNull()
  })
})

const assign = vi.fn()

function openBooking(detail = booking(), extra: Record<string, unknown> = {}) {
  signIn()
  const calls = mockApi({ 'GET /bookings/b1': json(200, { data: detail }), ...extra })
  renderApp(<BookingPage />, { route: '/bookings/b1', path: '/bookings/:id' })
  return calls
}

describe('a booking waiting for payment', () => {
  beforeEach(() => {
    vi.stubGlobal('location', { ...window.location, assign })
    assign.mockReset()
  })

  it('shows the code, the dates, the clock and one clear action', async () => {
    openBooking()
    expect(await screen.findByRole('heading', { level: 1, name: 'Honda Brio' })).toBeInTheDocument()
    expect(screen.getByText('RC-20261128-ABMLHR')).toHaveClass('mono')
    expect(screen.getByText(/Pickup 20 Dec 2026 · Return 23 Dec 2026/)).toBeInTheDocument()
    expect(screen.getByText(/Held for you until/)).toBeInTheDocument()
    expect(screen.getByRole('timer')).toHaveTextContent(/1\d:\d\d left|14:\d\d left/)
    expect(screen.getAllByRole('button', { name: /^Pay Rp/ })).toHaveLength(1)
    expect(screen.getByRole('button', { name: 'Pay Rp 1.050.000' })).toBeEnabled()
  })

  it('opens the payment page that the API returns', async () => {
    const calls = openBooking(booking(), { 'POST /bookings/b1/pay': json(200, { data: { order_id: 'o1', snap_token: 't', redirect_url: 'https://pay.example/snap/t', expires_at: '2026-11-28T08:00:00Z' } }) })
    await userEvent.click(await screen.findByRole('button', { name: 'Pay Rp 1.050.000' }))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://pay.example/snap/t'))
    expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1)
  })

  it('shows why paying failed in plain words and checks the booking again', async () => {
    const calls = openBooking(booking(), { 'POST /bookings/b1/pay': apiError(410, 'hold_expired', 'The payment window has expired') })
    await userEvent.click(await screen.findByRole('button', { name: 'Pay Rp 1.050.000' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('payment window has ended')
    expect(assign).not.toHaveBeenCalled()
    await waitFor(() => expect(calls.filter((call) => call.path === '/bookings/b1' && call.method === 'GET').length).toBeGreaterThan(1))
  })

  it('shows that payment is not available when the partner has not set it up', async () => {
    openBooking(booking(), { 'POST /bookings/b1/pay': apiError(503, 'payment_unavailable', 'Payments are not configured') })
    await userEvent.click(await screen.findByRole('button', { name: 'Pay Rp 1.050.000' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Payments are not available right now')
  })

  it('disables the pay button while the payment page is being prepared', async () => {
    let release: (response: Response) => void = () => undefined
    openBooking(booking(), { 'POST /bookings/b1/pay': () => new Promise<Response>((resolve) => (release = resolve)) as unknown as Response })
    await userEvent.click(await screen.findByRole('button', { name: 'Pay Rp 1.050.000' }))
    const busy = await screen.findByRole('button', { name: 'Pay Rp 1.050.000' })
    await waitFor(() => expect(busy).toHaveAttribute('aria-busy', 'true'))
    expect(busy).toBeDisabled()
    release(json(200, { data: { order_id: 'o', snap_token: 't', redirect_url: 'https://pay.example/x', expires_at: '2026-11-28T08:00:00Z' } }))
    await waitFor(() => expect(assign).toHaveBeenCalledTimes(1))
  })

  it('checks for the payment every few seconds and shows the confirmation when it arrives', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    signIn()
    let status: 'held' | 'confirmed' = 'held'
    const calls = mockApi({ 'GET /bookings/b1': () => json(200, { data: booking({ status, hold_expires_at: status === 'held' ? booking().hold_expires_at : null, payment: status === 'confirmed' ? { order_id: 'o1', status: 'paid', gross_amount: 1050000, refund_amount: 0 } : null }) }) })
    renderApp(<BookingPage />, { route: '/bookings/b1', path: '/bookings/:id' })
    await screen.findByRole('button', { name: 'Pay Rp 1.050.000' })
    status = 'confirmed'
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5100)
    })
    expect(await screen.findByText('Payment received')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Pay Rp/ })).not.toBeInTheDocument()
    expect(calls.filter((call) => call.path === '/bookings/b1').length).toBeGreaterThanOrEqual(2)
    expect(screen.getByRole('heading', { level: 1 })).toBeInTheDocument()
  })

  it('does not blank the page while it checks again', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    openBooking()
    await screen.findByRole('button', { name: 'Pay Rp 1.050.000' })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5100)
    })
    expect(screen.queryByText('Loading your booking…')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Pay Rp 1.050.000' })).toBeInTheDocument()
  })
})

describe('cancelling a booking', () => {
  it('asks first and names the action, and keeping the booking sends nothing', async () => {
    const calls = openBooking()
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel this booking' }))
    const dialog = screen.getByRole('dialog', { name: 'Cancel booking RC-20261128-ABMLHR?' })
    expect(within(dialog).getByText(/nothing is charged/)).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Keep the booking' }))
    expect(calls.some((call) => call.path.endsWith('/cancel'))).toBe(false)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('cancels an unpaid booking and says nothing was charged', async () => {
    let cancelled = false
    const calls = openBooking(booking(), {
      'GET /bookings/b1': () => json(200, { data: booking({ status: cancelled ? 'cancelled' : 'held' }) }),
      'POST /bookings/b1/cancel': () => {
        cancelled = true
        return json(200, { data: { ...booking({ status: 'cancelled' }), refund_amount: 0 } })
      },
    })
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel this booking' }))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel the booking' }))
    expect(await screen.findByText('The booking is cancelled. Nothing was charged.')).toBeInTheDocument()
    expect(calls.filter((call) => call.path === '/bookings/b1/cancel')).toHaveLength(1)
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Cancel this booking' })).not.toBeInTheDocument())
  })

  it('tells a customer who paid how much comes back', async () => {
    const paid = booking({ status: 'confirmed', hold_expires_at: null, payment: { order_id: 'o1', status: 'paid', gross_amount: 1050000, refund_amount: 0 } })
    openBooking(paid, { 'POST /bookings/b1/cancel': json(200, { data: { ...paid, status: 'cancelled', refund_amount: 525000 } }) })
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel this booking' }))
    expect(screen.getByText(/depends on how many days are left before pickup/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel the booking' }))
    expect(await screen.findByText('The booking is cancelled. Your refund is Rp 525.000. Our team will process it.')).toBeInTheDocument()
  })

  it('says plainly when a paid booking gets no refund', async () => {
    const paid = booking({ status: 'confirmed', hold_expires_at: null, payment: { order_id: 'o1', status: 'paid', gross_amount: 1050000, refund_amount: 0 } })
    openBooking(paid, { 'POST /bookings/b1/cancel': json(200, { data: { ...paid, status: 'cancelled', refund_amount: 0 } }) })
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel this booking' }))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel the booking' }))
    expect(await screen.findByText('The booking is cancelled. No refund applies this close to the pickup date.')).toBeInTheDocument()
  })

  it('shows the reason when the booking can no longer be cancelled', async () => {
    openBooking(booking({ status: 'confirmed', hold_expires_at: null }), { 'POST /bookings/b1/cancel': apiError(409, 'invalid_state', 'The rental has already started and can no longer be cancelled by the customer') })
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel this booking' }))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel the booking' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('already started')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('does not offer to cancel a booking that is already over', async () => {
    openBooking(booking({ status: 'completed', hold_expires_at: null }))
    await screen.findByRole('heading', { level: 1 })
    expect(screen.queryByRole('button', { name: 'Cancel this booking' })).not.toBeInTheDocument()
  })
})

describe('a booking in other states', () => {
  it('confirms a paid booking and shows the driver once there is one', async () => {
    openBooking(booking({ status: 'confirmed', rental_type: 'with_driver', hold_expires_at: null, driver: { full_name: 'Andi', phone: '0811' }, payment: { order_id: 'o1', status: 'paid', gross_amount: 1500000, refund_amount: 0 } }))
    expect(await screen.findByText('Payment received')).toBeInTheDocument()
    expect(screen.getByText(/Bring your booking code RC-20261128-ABMLHR/)).toBeInTheDocument()
    expect(screen.getByText('Andi, 0811')).toBeInTheDocument()
    expect(screen.getByText('Paid')).toBeInTheDocument()
    expect(screen.getByLabelText('Price')).toHaveTextContent('Driver, 3 days × Rp 150.000Rp 450.000')
    expect(screen.queryByText(/Held for you/)).not.toBeInTheDocument()
  })

  it('explains an expired hold', async () => {
    openBooking(booking({ status: 'expired', hold_expires_at: null }))
    expect(await screen.findByText(/payment window ended, so the car was released/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Pay Rp/ })).not.toBeInTheDocument()
  })

  it('shows a refund on the payment line', async () => {
    openBooking(booking({ status: 'cancelled', hold_expires_at: null, payment: { order_id: 'o1', status: 'refunded', gross_amount: 1050000, refund_amount: 1050000 } }))
    expect(await screen.findByText(/Refunded · refund Rp 1.050.000/)).toBeInTheDocument()
  })

  it('shows the history in plain words with times in WIB', async () => {
    openBooking(booking({ events: [{ from_status: null, to_status: 'held', note: null, created_at: '2026-11-28T07:00:00Z' }, { from_status: 'held', to_status: 'confirmed', note: 'payment received', created_at: '2026-11-28T07:05:00Z' }] }))
    expect(await screen.findByText('28 Nov 2026, 14:00 WIB · Waiting for payment')).toBeInTheDocument()
    expect(screen.getByText('28 Nov 2026, 14:05 WIB · Confirmed · payment received')).toBeInTheDocument()
  })

  it('says the booking was not found', async () => {
    signIn()
    mockApi({ 'GET /bookings/b1': apiError(404, 'not_found', 'Resource not found') })
    renderApp(<BookingPage />, { route: '/bookings/b1', path: '/bookings/:id' })
    expect(await screen.findByText('We could not find that booking')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to my bookings' })).toHaveAttribute('href', '/bookings')
  })
})
