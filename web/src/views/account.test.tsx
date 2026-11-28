import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, useLocation } from 'react-router-dom'
import { getRefreshToken, getSession } from '../api/session'
import { signIn } from '../test/data'
import { apiError, json, mockApi, renderApp, resetApp } from '../test/helpers'
import { AccountPage } from './AccountPage'

function LoginProbe() {
  return <p>Sign-in page {useLocation().search}</p>
}

afterEach(resetApp)

const savedUser = { id: 'u1', email: 'budi@example.com', full_name: 'Budi S', phone: '0812', role: 'customer', email_verified: true }

describe('profile', () => {
  it('shows the saved details and the email address as plain text', () => {
    signIn({ full_name: 'Budi Santoso', phone: '0811' })
    mockApi({})
    renderApp(<AccountPage />)
    expect(screen.getByLabelText('Full name')).toHaveValue('Budi Santoso')
    expect(screen.getByLabelText(/Phone number/)).toHaveValue('0811')
    expect(screen.getByText('Your email address is budi@example.com.')).toBeInTheDocument()
  })

  it('saves trimmed details and confirms', async () => {
    signIn()
    const calls = mockApi({ 'PATCH /me': json(200, { data: savedUser }) })
    renderApp(<AccountPage />)
    await userEvent.clear(screen.getByLabelText('Full name'))
    await userEvent.type(screen.getByLabelText('Full name'), '  Budi S  ')
    await userEvent.type(screen.getByLabelText(/Phone number/), ' 0812 ')
    await userEvent.click(screen.getByRole('button', { name: 'Save your details' }))
    expect(await screen.findByText('Your details are saved.')).toBeInTheDocument()
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ full_name: 'Budi S', phone: '0812' })
    expect(getSession().user?.full_name).toBe('Budi S')
  })

  it('asks for a name without calling the API', async () => {
    signIn()
    const calls = mockApi({})
    renderApp(<AccountPage />)
    await userEvent.clear(screen.getByLabelText('Full name'))
    await userEvent.click(screen.getByRole('button', { name: 'Save your details' }))
    expect(await screen.findByText('Enter your full name.')).toBeInTheDocument()
    expect(calls).toHaveLength(0)
  })

  it('shows a server problem next to the field and keeps what was typed', async () => {
    signIn()
    mockApi({ 'PATCH /me': apiError(422, 'validation_failed', 'Invalid input', { phone: 'invalid' }) })
    renderApp(<AccountPage />)
    await userEvent.type(screen.getByLabelText(/Phone number/), 'abc')
    await userEvent.click(screen.getByRole('button', { name: 'Save your details' }))
    await waitFor(() => expect(screen.getByLabelText(/Phone number/)).toHaveAttribute('aria-invalid', 'true'))
    expect(screen.getByLabelText(/Phone number/)).toHaveValue('abc')
  })

  it('shows a general failure as an alert', async () => {
    signIn()
    mockApi({ 'PATCH /me': apiError(500, 'internal', 'Something went wrong') })
    renderApp(<AccountPage />)
    await userEvent.click(screen.getByRole('button', { name: 'Save your details' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})

describe('email verification', () => {
  it('says a verified address is verified and offers no resend', () => {
    signIn()
    mockApi({})
    renderApp(<AccountPage />)
    expect(screen.getByText('Your email address is verified.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Send the link again' })).not.toBeInTheDocument()
  })

  it('warns about an unverified address and resends the link', async () => {
    signIn({ email_verified: false })
    const calls = mockApi({ 'POST /auth/resend-verification': json(200, { data: { message: 'ok' } }) })
    renderApp(<AccountPage />)
    expect(screen.getByText(/You need to verify budi@example.com before you can book a car/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Send the link again' }))
    expect(await screen.findByText('We sent the link again. It can take a minute to arrive.')).toBeInTheDocument()
    expect(calls.filter((call) => call.path === '/auth/resend-verification')).toHaveLength(1)
  })

  it('shows why the link could not be sent', async () => {
    signIn({ email_verified: false })
    mockApi({ 'POST /auth/resend-verification': apiError(429, 'rate_limited', 'Too many requests, try again later') })
    renderApp(<AccountPage />)
    await userEvent.click(screen.getByRole('button', { name: 'Send the link again' }))
    expect(await screen.findByText('Too many attempts. Wait a minute and try again.')).toBeInTheDocument()
  })

  it('welcomes a new customer who arrives from registration', () => {
    signIn({ email_verified: false })
    mockApi({})
    renderApp(<AccountPage />, { route: '/account?welcome=1' })
    expect(screen.getByText('Welcome')).toBeInTheDocument()
    expect(screen.getByText(/We sent a link to budi@example.com/)).toBeInTheDocument()
  })

  it('does not welcome a customer whose address is already verified', () => {
    signIn()
    mockApi({})
    renderApp(<AccountPage />, { route: '/account?welcome=1' })
    expect(screen.queryByText('Welcome')).not.toBeInTheDocument()
  })

  it('welcomes a new customer only while the address is unverified', () => {
    signIn({ email_verified: false })
    mockApi({})
    renderApp(<AccountPage />, { route: '/account' })
    expect(screen.queryByText('Welcome')).not.toBeInTheDocument()
  })
})

describe('changing the password', () => {
  function passwordSetup(routes: Record<string, unknown>) {
    signIn()
    localStorage.setItem('rentcar.refresh', 'refresh-1')
    const calls = mockApi(routes)
    renderApp(<AccountPage />, { route: '/account', path: '/account', extra: <Route path="/login" element={<LoginProbe />} /> })
    return calls
  }

  it('checks both fields before calling the API', async () => {
    const calls = passwordSetup({})
    await userEvent.click(screen.getByRole('button', { name: 'Change the password' }))
    expect(await screen.findByText('Enter your current password.')).toBeInTheDocument()
    expect(screen.getByText(/at least 8 characters|8 to 72 characters/i, { selector: '[id$="-error"], .field-error, p' })).toBeInTheDocument()
    expect(calls).toHaveLength(0)
  })

  it('changes it, signs out everywhere and sends the customer to sign in', async () => {
    const calls = passwordSetup({ 'POST /me/password': json(200, { data: { message: 'ok' } }), 'POST /auth/logout': json(200, { data: { message: 'ok' } }) })
    await userEvent.type(screen.getByLabelText('Current password'), 'old-password-1')
    await userEvent.type(screen.getByLabelText('New password'), 'new-password-22')
    await userEvent.click(screen.getByRole('button', { name: 'Change the password' }))
    expect(await screen.findByText(/Sign-in page/)).toHaveTextContent('?notice=signed-out-everywhere')
    expect(calls.find((call) => call.path === '/me/password')?.body).toEqual({ current_password: 'old-password-1', new_password: 'new-password-22' })
    expect(calls.some((call) => call.path === '/auth/logout')).toBe(true)
    expect(getSession().accessToken).toBeNull()
    expect(getRefreshToken()).toBeNull()
  })

  it('says the current password is wrong without signing the customer out', async () => {
    const refreshed = { data: { access_token: 'access-2', refresh_token: 'refresh-2', expires_in: 900, user: savedUser } }
    passwordSetup({ 'POST /me/password': apiError(401, 'unauthorized', 'Current password is incorrect'), 'POST /auth/refresh': json(200, refreshed) })
    await userEvent.type(screen.getByLabelText('Current password'), 'wrong-password')
    await userEvent.type(screen.getByLabelText('New password'), 'new-password-22')
    await userEvent.click(screen.getByRole('button', { name: 'Change the password' }))
    expect(await screen.findByText('That is not your current password.')).toBeInTheDocument()
    expect(getSession().accessToken).toBe('access-2')
    expect(screen.getByLabelText('New password')).toHaveValue('new-password-22')
  })

  it('shows other failures as an alert', async () => {
    passwordSetup({ 'POST /me/password': apiError(500, 'internal', 'Something went wrong') })
    await userEvent.type(screen.getByLabelText('Current password'), 'old-password-1')
    await userEvent.type(screen.getByLabelText('New password'), 'new-password-22')
    await userEvent.click(screen.getByRole('button', { name: 'Change the password' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(getSession().accessToken).toBe('access-1')
  })
})
