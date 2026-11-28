'use client'

import { useEffect, useRef, useState } from 'react'
import { Link, useSearchParams } from '~nav'
import { asApiError } from '../api/errors'
import { verifyEmail } from '../api/queries'
import { useAuth } from '../auth/AuthContext'
import { Alert } from '../components/Alert'
import { LoadingState } from '../components/States'
import { useTitle } from '../lib/useTitle'

type Outcome = { status: 'verifying' } | { status: 'done' } | { status: 'failed'; message: string }

export function VerifyEmailPage() {
  useTitle('Verify your email')
  const [params] = useSearchParams()
  const token = params.get('token') ?? ''
  const { user, reloadUser } = useAuth()
  const [outcome, setOutcome] = useState<Outcome>(token ? { status: 'verifying' } : { status: 'failed', message: 'This link is incomplete. Open the link from the email again.' })
  const started = useRef(false)

  useEffect(() => {
    if (!token || started.current) return
    started.current = true
    verifyEmail(token).then(
      async () => {
        if (user) await reloadUser().catch(() => undefined)
        setOutcome({ status: 'done' })
      },
      (error: unknown) => setOutcome({ status: 'failed', message: asApiError(error).message }),
    )
    // The link works once, so it must run once even if the page renders again.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token])

  return (
    <div className="stack">
      <h1>Verify your email</h1>
      {outcome.status === 'verifying' && <LoadingState label="Confirming your email address" />}
      {outcome.status === 'done' && (
        <>
          <Alert kind="success">Your email address is verified. You can book a car now.</Alert>
          <p>
            <Link className="btn btn-primary" to="/">
              Find a car
            </Link>
          </p>
        </>
      )}
      {outcome.status === 'failed' && (
        <>
          <Alert kind="error">{outcome.message}</Alert>
          <p>{user ? <Link to="/account">Go to your account to get a new link</Link> : <Link to="/login?next=/account">Sign in to get a new link</Link>}</p>
        </>
      )}
    </div>
  )
}
