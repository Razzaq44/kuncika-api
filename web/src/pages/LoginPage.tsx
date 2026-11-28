import { useState } from 'react'
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { asApiError } from '../api/errors'
import { useAuth } from '../auth/AuthContext'
import { Alert } from '../components/Alert'
import { TextField } from '../components/TextField'
import { useForm } from '../lib/useForm'
import { useTitle } from '../lib/useTitle'
import { emailProblem, requiredText, safeNext } from '../lib/validation'

export function LoginPage() {
  useTitle('Sign in')
  const { login } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()
  const [params] = useSearchParams()
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const notice = (location.state as { notice?: string } | null)?.notice

  const form = useForm({ email: '', password: '' }, (values) => ({
    email: emailProblem(values.email),
    password: requiredText(values.password, 'Enter your password.'),
  }))

  const submit = form.submit(async (values) => {
    setBusy(true)
    setFailure(null)
    try {
      await login(values.email.trim(), values.password)
      navigate(safeNext(params.get('next')), { replace: true })
    } catch (error) {
      setFailure(asApiError(error).message)
    } finally {
      setBusy(false)
    }
  })

  return (
    <div className="stack form-narrow">
      <h1>Sign in</h1>
      {notice && <Alert kind="success">{notice}</Alert>}
      {failure && <Alert kind="error">{failure}</Alert>}
      <form className="form-grid" onSubmit={submit} noValidate>
        <p className="muted">All fields are required.</p>
        <TextField label="Email address" type="email" autoComplete="email" inputMode="email" {...form.bind('email')} />
        <TextField label="Password" type="password" autoComplete="current-password" {...form.bind('password')} />
        <button type="submit" className="btn btn-primary" disabled={busy}>
          {busy ? 'Signing in…' : 'Sign in'}
        </button>
      </form>
      <p>
        <Link to="/forgot-password">Forgot your password?</Link>
      </p>
      <p>
        New here? <Link to="/register">Create an account</Link>
      </p>
    </div>
  )
}
