import { useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { asApiError, describeField } from '../api/errors'
import { changePassword, resendVerification, updateMe } from '../api/queries'
import { setUser } from '../api/session'
import { useAuth } from '../auth/AuthContext'
import { Alert } from '../components/Alert'
import { TextField } from '../components/TextField'
import { useForm } from '../lib/useForm'
import { useTitle } from '../lib/useTitle'
import { newPasswordProblem, requiredText } from '../lib/validation'

export function AccountPage() {
  useTitle('Account')
  const { user, logout } = useAuth()
  const location = useLocation()
  const navigate = useNavigate()
  const welcome = (location.state as { welcome?: boolean } | null)?.welcome
  const [profileMessage, setProfileMessage] = useState<{ kind: 'success' | 'error'; text: string } | null>(null)
  const [verifyMessage, setVerifyMessage] = useState<string | null>(null)
  const [passwordFailure, setPasswordFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState<'profile' | 'password' | null>(null)

  const profile = useForm({ full_name: user?.full_name ?? '', phone: user?.phone ?? '' }, (values) => ({ full_name: requiredText(values.full_name, 'Enter your full name.') }))
  const password = useForm({ current_password: '', new_password: '' }, (values) => ({
    current_password: requiredText(values.current_password, 'Enter your current password.'),
    new_password: newPasswordProblem(values.new_password),
  }))

  const saveProfile = profile.submit(async (values) => {
    setBusy('profile')
    setProfileMessage(null)
    try {
      const result = await updateMe({ full_name: values.full_name.trim(), phone: values.phone.trim() })
      setUser(result.data)
      setProfileMessage({ kind: 'success', text: 'Your details are saved.' })
    } catch (error) {
      const problem = asApiError(error)
      if (problem.fields.full_name || problem.fields.phone) {
        profile.setServerErrors({ full_name: problem.fields.full_name && describeField(problem.fields.full_name), phone: problem.fields.phone && describeField(problem.fields.phone) })
      } else setProfileMessage({ kind: 'error', text: problem.message })
    } finally {
      setBusy(null)
    }
  })

  const savePassword = password.submit(async (values) => {
    setBusy('password')
    setPasswordFailure(null)
    try {
      await changePassword(values.current_password, values.new_password)
      await logout()
      navigate('/login', { replace: true, state: { notice: 'Your password was changed and you were signed out everywhere. Sign in with the new password.' } })
    } catch (error) {
      const problem = asApiError(error)
      if (problem.status === 401 || problem.code === 'unauthorized') password.setServerErrors({ current_password: 'That is not your current password.' })
      else setPasswordFailure(problem.message)
    } finally {
      setBusy(null)
    }
  })

  const resend = async () => {
    setVerifyMessage(null)
    try {
      await resendVerification()
      setVerifyMessage('We sent the link again. It can take a minute to arrive.')
    } catch (error) {
      setVerifyMessage(asApiError(error).message)
    }
  }

  if (!user) return null
  return (
    <div className="stack-large form-narrow">
      <h1>Your account</h1>
      {welcome && !user.email_verified && (
        <Alert kind="success" title="Welcome">
          Your account is ready. We sent a link to {user.email}; open it to verify your address before you book.
        </Alert>
      )}

      <section className="stack" aria-labelledby="profile">
        <h2 id="profile">Your details</h2>
        {profileMessage && <Alert kind={profileMessage.kind}>{profileMessage.text}</Alert>}
        <form className="form-grid" onSubmit={saveProfile} noValidate>
          <p className="muted">Your email address is {user.email}.</p>
          <TextField label="Full name" autoComplete="name" {...profile.bind('full_name')} />
          <TextField label="Phone number" type="tel" autoComplete="tel" inputMode="tel" optional {...profile.bind('phone')} />
          <button type="submit" className="btn btn-primary" disabled={busy === 'profile'}>
            {busy === 'profile' ? 'Saving…' : 'Save your details'}
          </button>
        </form>
      </section>

      <section className="stack" aria-labelledby="verification">
        <h2 id="verification">Email verification</h2>
        {user.email_verified ? (
          <p>Your email address is verified.</p>
        ) : (
          <>
            <Alert kind="warning" title="Not verified yet">
              You need to verify {user.email} before you can book a car.
            </Alert>
            <div>
              <button type="button" className="btn" onClick={resend}>
                Send the link again
              </button>
            </div>
            {verifyMessage && <p role="status">{verifyMessage}</p>}
          </>
        )}
      </section>

      <section className="stack" aria-labelledby="password">
        <h2 id="password">Change your password</h2>
        {passwordFailure && <Alert kind="error">{passwordFailure}</Alert>}
        <form className="form-grid" onSubmit={savePassword} noValidate>
          <p className="muted">After you change it, you are signed out on every device.</p>
          <TextField label="Current password" type="password" autoComplete="current-password" {...password.bind('current_password')} />
          <TextField label="New password" type="password" autoComplete="new-password" hint="Use 8 to 72 characters." {...password.bind('new_password')} />
          <button type="submit" className="btn btn-primary" disabled={busy === 'password'}>
            {busy === 'password' ? 'Changing…' : 'Change the password'}
          </button>
        </form>
      </section>
    </div>
  )
}
