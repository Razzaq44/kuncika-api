import { useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { asApiError } from '../api/errors'
import { resetPassword } from '../api/queries'
import { Alert } from '../components/Alert'
import { TextField } from '../components/TextField'
import { useForm } from '../lib/useForm'
import { useTitle } from '../lib/useTitle'
import { newPasswordProblem } from '../lib/validation'

export function ResetPasswordPage() {
  useTitle('Choose a new password')
  const [params] = useSearchParams()
  const token = params.get('token') ?? ''
  const navigate = useNavigate()
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const form = useForm({ new_password: '' }, (values) => ({ new_password: newPasswordProblem(values.new_password) }))

  const submit = form.submit(async (values) => {
    setBusy(true)
    setFailure(null)
    try {
      await resetPassword(token, values.new_password)
      navigate('/login', { replace: true, state: { notice: 'Your password was changed. Sign in with the new password.' } })
    } catch (error) {
      setFailure(asApiError(error).message)
    } finally {
      setBusy(false)
    }
  })

  if (!token) {
    return (
      <div className="stack form-narrow">
        <h1>Choose a new password</h1>
        <Alert kind="error">This link is incomplete. Open the link from the email again, or ask for a new one.</Alert>
        <p>
          <Link to="/forgot-password">Send me a new link</Link>
        </p>
      </div>
    )
  }

  return (
    <div className="stack form-narrow">
      <h1>Choose a new password</h1>
      {failure && (
        <Alert kind="error">
          {failure} <Link to="/forgot-password">Send me a new link</Link>
        </Alert>
      )}
      <form className="form-grid" onSubmit={submit} noValidate>
        <TextField label="New password" type="password" autoComplete="new-password" hint="Use 8 to 72 characters." {...form.bind('new_password')} />
        <button type="submit" className="btn btn-primary" disabled={busy}>
          {busy ? 'Saving…' : 'Save the new password'}
        </button>
      </form>
    </div>
  )
}
