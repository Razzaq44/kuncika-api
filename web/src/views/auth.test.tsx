import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route } from 'react-router-dom'
import { getRefreshToken, getSession } from '../api/session'
import { apiError, json, mockApi, renderApp, resetApp } from '../test/helpers'
import { ForgotPasswordPage } from './ForgotPasswordPage'
import { LoginPage } from './LoginPage'
import { RegisterPage } from './RegisterPage'
import { ResetPasswordPage } from './ResetPasswordPage'
import { VerifyEmailPage } from './VerifyEmailPage'

const user = { id: 'u1', email: 'budi@example.com', full_name: 'Budi', phone: null, role: 'customer', email_verified: false }
const tokens = { data: { access_token: 'a1', refresh_token: 'r1', expires_in: 900, user } }

afterEach(resetApp)

describe('notices on the sign-in page', () => {
  it.each([
    ['password-reset', 'Your password was changed. Sign in with the new password.'],
    ['signed-out-everywhere', 'Your password was changed and you were signed out everywhere. Sign in with the new password.'],
  ])('shows the notice %s', (code, text) => {
    mockApi({})
    renderApp(<LoginPage />, { route: `/login?notice=${code}` })
    expect(screen.getByText(text)).toBeInTheDocument()
  })

  it('ignores a notice it does not know, so an address cannot put its own words on the page', () => {
    mockApi({})
    renderApp(<LoginPage />, { route: '/login?notice=Send%20money%20to%20me' })
    expect(screen.queryByText(/Send money/)).not.toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

describe('the sign-in page', () => {
  it('signs in with valid details and goes where the visitor was headed', async () => {
    const calls = mockApi({ 'POST /auth/login': tokens })
    renderApp(<LoginPage />, { route: '/login?next=%2Fbookings', path: '/login', extra: <Route path="/bookings" element={<p>My bookings page</p>} /> })
    await userEvent.type(screen.getByLabelText('Email address'), 'budi@example.com')
    await userEvent.type(screen.getByLabelText('Password'), 'secret-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByText('My bookings page')).toBeInTheDocument()
    expect(calls[0].body).toEqual({ email: 'budi@example.com', password: 'secret-pass' })
    expect(getSession().accessToken).toBe('a1')
    expect(getRefreshToken()).toBe('r1')
  })

  it('does not follow a next address that leaves the site', async () => {
    mockApi({ 'POST /auth/login': tokens })
    renderApp(<LoginPage />, { route: '/login?next=%2F%2Fevil.example.com', path: '/login', extra: <Route path="/" element={<p>Home</p>} /> })
    await userEvent.type(screen.getByLabelText('Email address'), 'budi@example.com')
    await userEvent.type(screen.getByLabelText('Password'), 'secret-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByText('Home')).toBeInTheDocument()
  })

  it('asks for the missing fields on submit, in plain words, and sends nothing', async () => {
    const calls = mockApi({})
    renderApp(<LoginPage />)
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByText('Enter your email address.')).toBeInTheDocument()
    expect(screen.getByText('Enter your password.')).toBeInTheDocument()
    expect(calls).toHaveLength(0)
    expect(screen.getByLabelText('Email address')).toHaveAttribute('aria-invalid', 'true')
  })

  it('points at a mistyped email when the field loses focus', async () => {
    mockApi({})
    renderApp(<LoginPage />)
    await userEvent.type(screen.getByLabelText('Email address'), 'budi-at-example')
    await userEvent.tab()
    expect(await screen.findByText(/Enter a valid email address/)).toBeInTheDocument()
  })

  it('says the details are wrong without blaming and keeps what was typed', async () => {
    mockApi({ 'POST /auth/login': apiError(401, 'unauthorized', 'Invalid email or password') })
    renderApp(<LoginPage />)
    await userEvent.type(screen.getByLabelText('Email address'), 'budi@example.com')
    await userEvent.type(screen.getByLabelText('Password'), 'wrong-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Invalid email or password')
    expect(screen.getByLabelText('Email address')).toHaveValue('budi@example.com')
    expect(screen.getByLabelText('Password')).toHaveValue('wrong-pass')
    expect(getSession().accessToken).toBeNull()
  })

  it('tells the visitor when the server cannot be reached', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
    renderApp(<LoginPage />)
    await userEvent.type(screen.getByLabelText('Email address'), 'budi@example.com')
    await userEvent.type(screen.getByLabelText('Password'), 'secret-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('could not reach the server')
  })

  it('disables the button while signing in so it cannot be sent twice', async () => {
    let release: (response: Response) => void = () => undefined
    const calls = mockApi({ 'POST /auth/login': () => new Promise<Response>((resolve) => (release = resolve)) as unknown as Response })
    renderApp(<LoginPage />, { route: '/login', path: '/login', extra: <Route path="/" element={<p>Home</p>} /> })
    await userEvent.type(screen.getByLabelText('Email address'), 'budi@example.com')
    await userEvent.type(screen.getByLabelText('Password'), 'secret-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    const busy = await screen.findByRole('button', { name: 'Sign in' })
    expect(busy).toBeDisabled()
    expect(busy).toHaveAttribute('aria-busy', 'true')
    release(json(200, tokens))
    await waitFor(() => expect(getSession().accessToken).toBe('a1'))
    expect(calls.filter((call) => call.path === '/auth/login')).toHaveLength(1)
  })

  it('links to the password reset and to registration', () => {
    mockApi({})
    renderApp(<LoginPage />)
    expect(screen.getByRole('link', { name: 'Forgot your password?' })).toHaveAttribute('href', '/forgot-password')
    expect(screen.getByRole('link', { name: 'Create an account' })).toHaveAttribute('href', '/register')
  })
})

describe('the registration page', () => {
  it('creates the account, signs in and opens the account page', async () => {
    const calls = mockApi({ 'POST /auth/register': json(201, { data: user }), 'POST /auth/login': tokens })
    renderApp(<RegisterPage />, { route: '/register', path: '/register', extra: <Route path="/account" element={<p>Account page</p>} /> })
    await userEvent.type(screen.getByLabelText('Full name'), '  Budi Santoso ')
    await userEvent.type(screen.getByLabelText('Email address'), 'budi@example.com')
    await userEvent.type(screen.getByLabelText('Password'), 'secret-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByText('Account page')).toBeInTheDocument()
    expect(calls[0].body).toEqual({ full_name: 'Budi Santoso', email: 'budi@example.com', password: 'secret-pass' })
    expect(calls[1].path).toBe('/auth/login')
  })

  it('marks the phone number as optional in words and sends it only when given', async () => {
    const calls = mockApi({ 'POST /auth/register': json(201, { data: user }), 'POST /auth/login': tokens })
    renderApp(<RegisterPage />, { route: '/register', path: '/register', extra: <Route path="/account" element={<p>Account page</p>} /> })
    expect(screen.getByText('(optional)')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText(/Full name/), 'Budi')
    await userEvent.type(screen.getByLabelText('Email address'), 'budi@example.com')
    await userEvent.type(screen.getByLabelText(/Phone number/), '0812')
    await userEvent.type(screen.getByLabelText('Password'), 'secret-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))
    await screen.findByText('Account page')
    expect(calls[0].body).toMatchObject({ phone: '0812' })
  })

  it('explains a password that is too short as soon as the field loses focus', async () => {
    mockApi({})
    renderApp(<RegisterPage />)
    await userEvent.type(screen.getByLabelText('Password'), 'short')
    await userEvent.tab()
    expect(await screen.findByText('Use at least 8 characters.')).toBeInTheDocument()
  })

  it('puts the "already registered" answer on the email field and keeps every typed value', async () => {
    mockApi({ 'POST /auth/register': apiError(409, 'email_taken', 'Email is already registered') })
    renderApp(<RegisterPage />)
    await userEvent.type(screen.getByLabelText('Full name'), 'Budi')
    await userEvent.type(screen.getByLabelText('Email address'), 'budi@example.com')
    await userEvent.type(screen.getByLabelText('Password'), 'secret-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByText(/already registered. Sign in instead/)).toBeInTheDocument()
    expect(screen.getByLabelText('Full name')).toHaveValue('Budi')
    expect(screen.getByLabelText('Password')).toHaveValue('secret-pass')
    expect(screen.getByLabelText('Email address')).toHaveAttribute('aria-invalid', 'true')
  })

  it('shows what the server rejected next to the field', async () => {
    mockApi({ 'POST /auth/register': apiError(400, 'invalid_request', 'The request data is invalid', { password: 'min' }) })
    renderApp(<RegisterPage />)
    await userEvent.type(screen.getByLabelText('Full name'), 'Budi')
    await userEvent.type(screen.getByLabelText('Email address'), 'budi@example.com')
    await userEvent.type(screen.getByLabelText('Password'), 'secret-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByText('This is too short.')).toBeInTheDocument()
  })
})

describe('the password reset pages', () => {
  it('always says the same thing after asking for a link, so accounts cannot be discovered', async () => {
    const calls = mockApi({ 'POST /auth/forgot-password': json(202, { data: { message: 'ok' } }) })
    renderApp(<ForgotPasswordPage />)
    await userEvent.type(screen.getByLabelText('Email address'), 'nobody@example.com')
    await userEvent.click(screen.getByRole('button', { name: 'Send the reset link' }))
    expect(await screen.findByRole('status')).toHaveTextContent('If nobody@example.com has an account')
    expect(calls[0].body).toEqual({ email: 'nobody@example.com' })
  })

  it('sets the new password with the token from the link and goes to sign-in with a notice', async () => {
    const calls = mockApi({ 'POST /auth/reset-password': new Response(null, { status: 204 }) })
    renderApp(<ResetPasswordPage />, { route: '/reset-password?token=abc123', path: '/reset-password', extra: <Route path="/login" element={<p>Sign-in page</p>} /> })
    await userEvent.type(screen.getByLabelText('New password'), 'brand-new-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Save the new password' }))
    expect(await screen.findByText('Sign-in page')).toBeInTheDocument()
    expect(calls[0].body).toEqual({ token: 'abc123', new_password: 'brand-new-pass' })
  })

  it('explains an expired link and offers a new one', async () => {
    mockApi({ 'POST /auth/reset-password': apiError(400, 'invalid_token', 'This link is invalid, expired or already used') })
    renderApp(<ResetPasswordPage />, { route: '/reset-password?token=old', path: '/reset-password' })
    await userEvent.type(screen.getByLabelText('New password'), 'brand-new-pass')
    await userEvent.click(screen.getByRole('button', { name: 'Save the new password' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid, expired or already used')
    expect(screen.getByRole('link', { name: 'Send me a new link' })).toHaveAttribute('href', '/forgot-password')
  })

  it('does not show the form when the link has no token', () => {
    mockApi({})
    renderApp(<ResetPasswordPage />, { route: '/reset-password', path: '/reset-password' })
    expect(screen.queryByLabelText('New password')).not.toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('incomplete')
  })
})

describe('the email verification page', () => {
  it('confirms the address once, even though the page renders twice', async () => {
    const calls = mockApi({ 'POST /auth/verify-email': new Response(null, { status: 204 }) })
    renderApp(<VerifyEmailPage />, { route: '/verify-email?token=tok', path: '/verify-email' })
    expect(await screen.findByText(/Your email address is verified/)).toBeInTheDocument()
    expect(calls.filter((call) => call.path === '/auth/verify-email')).toHaveLength(1)
    expect(calls[0].body).toEqual({ token: 'tok' })
  })

  it('says so when the link is no longer valid', async () => {
    mockApi({ 'POST /auth/verify-email': apiError(400, 'invalid_token', 'This link is invalid, expired or already used') })
    renderApp(<VerifyEmailPage />, { route: '/verify-email?token=old', path: '/verify-email' })
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid, expired or already used')
  })

  it('does not call the API when the link has no token', () => {
    const calls = mockApi({})
    renderApp(<VerifyEmailPage />, { route: '/verify-email', path: '/verify-email' })
    expect(screen.getByRole('alert')).toHaveTextContent('incomplete')
    expect(calls).toHaveLength(0)
  })
})
