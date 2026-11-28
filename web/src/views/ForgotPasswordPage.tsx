'use client'

import { useState } from 'react'
import { Link } from '~nav'
import { forgotPassword } from '../api/queries'
import { asApiError } from '../api/errors'
import { Alert } from '../components/Alert'
import { TextField } from '../components/TextField'
import { useForm } from '../lib/useForm'
import { useTitle } from '../lib/useTitle'
import { emailProblem } from '../lib/validation'

export function ForgotPasswordPage() {
  useTitle('Reset your password')
  const [sentTo, setSentTo] = useState<string | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const form = useForm({ email: '' }, (values) => ({ email: emailProblem(values.email) }))

  const submit = form.submit(async (values) => {
    setBusy(true)
    setFailure(null)
    try {
      await forgotPassword(values.email.trim())
      setSentTo(values.email.trim())
    } catch (error) {
      setFailure(asApiError(error).message)
    } finally {
      setBusy(false)
    }
  })

  return (
    <div className="stack form-narrow">
      <h1>Reset your password</h1>
      {sentTo ? (
        <Alert kind="success">
          If {sentTo} has an account, we sent it a link to choose a new password. The link works for 1 hour. Check your spam folder if you do not see it.
        </Alert>
      ) : (
        <>
          {failure && <Alert kind="error">{failure}</Alert>}
          <form className="form-grid" onSubmit={submit} noValidate>
            <p className="muted">Enter the email address of your account and we will send you a link.</p>
            <TextField label="Email address" type="email" autoComplete="email" inputMode="email" {...form.bind('email')} />
            <button type="submit" className="btn btn-primary" disabled={busy}>
              {busy ? 'Sending…' : 'Send the reset link'}
            </button>
          </form>
        </>
      )}
      <p>
        <Link to="/login">Back to sign in</Link>
      </p>
    </div>
  )
}
