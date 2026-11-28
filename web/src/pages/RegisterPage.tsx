import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { ApiError, asApiError, describeField } from '../api/errors'
import { useAuth } from '../auth/AuthContext'
import { Alert } from '../components/Alert'
import { TextField } from '../components/TextField'
import { useForm } from '../lib/useForm'
import { useTitle } from '../lib/useTitle'
import { emailProblem, newPasswordProblem, requiredText } from '../lib/validation'

export function RegisterPage() {
  useTitle('Create an account')
  const { register } = useAuth()
  const navigate = useNavigate()
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const form = useForm({ full_name: '', email: '', phone: '', password: '' }, (values) => ({
    full_name: requiredText(values.full_name, 'Enter your full name.'),
    email: emailProblem(values.email),
    password: newPasswordProblem(values.password),
  }))

  const submit = form.submit(async (values) => {
    setBusy(true)
    setFailure(null)
    try {
      await register({ full_name: values.full_name.trim(), email: values.email.trim(), password: values.password, phone: values.phone.trim() || undefined })
      navigate('/account', { replace: true, state: { welcome: true } })
    } catch (error) {
      const problem = asApiError(error)
      if (problem.code === 'email_taken') form.setServerErrors({ email: 'That email address is already registered. Sign in instead.' })
      else if (Object.keys(problem.fields).length > 0) form.setServerErrors(serverFields(problem))
      else setFailure(problem.message)
    } finally {
      setBusy(false)
    }
  })

  return (
    <div className="stack form-narrow">
      <h1>Create an account</h1>
      {failure && <Alert kind="error">{failure}</Alert>}
      <form className="form-grid" onSubmit={submit} noValidate>
        <p className="muted">All fields are required unless marked optional.</p>
        <TextField label="Full name" autoComplete="name" {...form.bind('full_name')} />
        <TextField label="Email address" type="email" autoComplete="email" inputMode="email" {...form.bind('email')} />
        <TextField label="Phone number" type="tel" autoComplete="tel" inputMode="tel" optional {...form.bind('phone')} />
        <TextField label="Password" type="password" autoComplete="new-password" hint="Use 8 to 72 characters." {...form.bind('password')} />
        <button type="submit" className="btn btn-primary" disabled={busy}>
          {busy ? 'Creating your account…' : 'Create account'}
        </button>
      </form>
      <p>
        Already have an account? <Link to="/login">Sign in</Link>
      </p>
    </div>
  )
}

function serverFields(problem: ApiError): Partial<Record<'full_name' | 'email' | 'phone' | 'password', string>> {
  const result: Partial<Record<'full_name' | 'email' | 'phone' | 'password', string>> = {}
  for (const name of ['full_name', 'email', 'phone', 'password'] as const) {
    if (problem.fields[name]) result[name] = describeField(problem.fields[name])
  }
  return result
}
