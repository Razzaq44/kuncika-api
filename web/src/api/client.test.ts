import { api, refreshSession, unwrap } from './client'
import { ApiError } from './errors'
import { clearSession, getRefreshToken, getSession, setSession, type TokenPair } from './session'

const user = { id: 'u1', email: 'budi@example.com', full_name: 'Budi', phone: null, role: 'customer', email_verified: true } as const

function pair(access: string, refresh: string): TokenPair {
  return { access_token: access, refresh_token: refresh, expires_in: 900, user }
}

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

type Handler = (request: Request) => Response | Promise<Response>

function serve(handler: Handler) {
  const calls: { url: string; auth: string | null; body: string }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string, init?: RequestInit) => {
      const request = input instanceof Request ? input : new Request(new URL(input, 'http://localhost'), init)
      calls.push({ url: new URL(request.url).pathname, auth: request.headers.get('Authorization'), body: await request.clone().text() })
      return handler(request)
    }),
  )
  return calls
}

afterEach(() => {
  vi.unstubAllGlobals()
  clearSession()
})

describe('the API client', () => {
  it('sends the access token and unwraps the data', async () => {
    setSession(pair('access-1', 'refresh-1'))
    const calls = serve(() => json(200, { data: { id: 'u1' } }))
    const result = await unwrap(api.GET('/me'))
    expect(result).toEqual({ data: { id: 'u1' } })
    expect(calls[0].auth).toBe('Bearer access-1')
  })

  it('sends no token when nobody is signed in', async () => {
    const calls = serve(() => json(200, { data: [], meta: { page: 1, per_page: 20, total: 0 } }))
    await unwrap(api.GET('/cars', { params: { query: {} } }))
    expect(calls[0].auth).toBeNull()
  })

  it('turns an error response into an ApiError', async () => {
    serve(() => json(409, { error: { code: 'car_unavailable', message: 'The car is not available on those dates', details: {} } }))
    const failure = await unwrap(api.GET('/me')).catch((error: unknown) => error)
    expect(failure).toBeInstanceOf(ApiError)
    expect((failure as ApiError).status).toBe(409)
    expect((failure as ApiError).code).toBe('car_unavailable')
  })

  it('turns a network failure into a friendly error', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
    const failure = await unwrap(api.GET('/me')).catch((error: unknown) => error)
    expect((failure as ApiError).code).toBe('network')
  })

  describe('an expired access token', () => {
    it('is refreshed once and the request is repeated with the new token', async () => {
      setSession(pair('old-access', 'refresh-1'))
      const calls = serve((request) => {
        const path = new URL(request.url).pathname
        if (path === '/api/v1/auth/refresh') return json(200, { data: pair('new-access', 'refresh-2') })
        return request.headers.get('Authorization') === 'Bearer new-access' ? json(200, { data: { id: 'u1' } }) : json(401, { error: { code: 'unauthorized', message: 'Invalid or expired token', details: {} } })
      })
      const result = await unwrap(api.GET('/me'))
      expect(result).toEqual({ data: { id: 'u1' } })
      expect(calls.map((call) => `${call.url} ${call.auth ?? '-'}`)).toEqual([
        '/api/v1/me Bearer old-access',
        '/api/v1/auth/refresh -',
        '/api/v1/me Bearer new-access',
      ])
      expect(getRefreshToken()).toBe('refresh-2')
      expect(getSession().accessToken).toBe('new-access')
    })

    it('is refreshed only once when several requests fail together (refresh tokens are single use)', async () => {
      setSession(pair('old-access', 'refresh-1'))
      let refreshes = 0
      serve(async (request) => {
        const path = new URL(request.url).pathname
        if (path === '/api/v1/auth/refresh') {
          refreshes++
          await new Promise((resolve) => setTimeout(resolve, 20))
          return json(200, { data: pair('new-access', 'refresh-2') })
        }
        return request.headers.get('Authorization') === 'Bearer new-access' ? json(200, { data: { id: 'u1' } }) : json(401, { error: { code: 'unauthorized', message: 'x', details: {} } })
      })
      const results = await Promise.all([unwrap(api.GET('/me')), unwrap(api.GET('/me')), unwrap(api.GET('/me'))])
      expect(results).toHaveLength(3)
      expect(refreshes).toBe(1)
    })

    it('repeats a request that has a body', async () => {
      setSession(pair('old-access', 'refresh-1'))
      const calls = serve((request) => {
        const path = new URL(request.url).pathname
        if (path === '/api/v1/auth/refresh') return json(200, { data: pair('new-access', 'refresh-2') })
        return request.headers.get('Authorization') === 'Bearer new-access' ? json(201, { data: { id: 'b1' } }) : json(401, { error: { code: 'unauthorized', message: 'x', details: {} } })
      })
      await unwrap(api.POST('/bookings', { body: { car_id: 'c1', rental_type: 'self_drive', start_date: '2026-12-20', end_date: '2026-12-23' } }))
      const bookings = calls.filter((call) => call.url === '/api/v1/bookings')
      expect(bookings).toHaveLength(2)
      expect(bookings[1].body).toBe(bookings[0].body)
      expect(bookings[1].body).toContain('2026-12-23')
    })

    it('ends the session when the refresh token no longer works', async () => {
      setSession(pair('old-access', 'refresh-1'))
      serve(() => json(401, { error: { code: 'unauthorized', message: 'Invalid or expired token', details: {} } }))
      const failure = await unwrap(api.GET('/me')).catch((error: unknown) => error)
      expect((failure as ApiError).status).toBe(401)
      expect(getSession().accessToken).toBeNull()
      expect(getRefreshToken()).toBeNull()
    })

    it.each([429, 500, 503])('keeps the session when the refresh answers %i, because the token may still be good', async (status) => {
      setSession(pair('old-access', 'refresh-1'))
      serve((request) => {
        const path = new URL(request.url).pathname
        if (path === '/api/v1/auth/refresh') return json(status, { error: { code: 'rate_limited', message: 'slow down', details: {} } })
        return json(401, { error: { code: 'unauthorized', message: 'x', details: {} } })
      })
      const failure = await unwrap(api.GET('/me')).catch((error: unknown) => error)
      expect((failure as ApiError).status).toBe(401)
      expect(getRefreshToken()).toBe('refresh-1')
    })

    it('keeps the session when the refresh cannot reach the server', async () => {
      setSession(pair('old-access', 'refresh-1'))
      serve((request) => {
        if (new URL(request.url).pathname === '/api/v1/auth/refresh') throw new TypeError('network down')
        return json(401, { error: { code: 'unauthorized', message: 'x', details: {} } })
      })
      await unwrap(api.GET('/me')).catch(() => undefined)
      expect(getRefreshToken()).toBe('refresh-1')
    })

    it('does not loop when the repeated request is rejected again', async () => {
      setSession(pair('old-access', 'refresh-1'))
      const calls = serve((request) => {
        const path = new URL(request.url).pathname
        if (path === '/api/v1/auth/refresh') return json(200, { data: pair('new-access', 'refresh-2') })
        return json(401, { error: { code: 'unauthorized', message: 'x', details: {} } })
      })
      const failure = await unwrap(api.GET('/me')).catch((error: unknown) => error)
      expect((failure as ApiError).status).toBe(401)
      expect(calls.filter((call) => call.url === '/api/v1/auth/refresh')).toHaveLength(1)
    })

    it('does not try to refresh when nobody was signed in', async () => {
      const calls = serve(() => json(401, { error: { code: 'unauthorized', message: 'x', details: {} } }))
      await unwrap(api.GET('/me')).catch(() => undefined)
      expect(calls).toHaveLength(1)
    })

    it('does not refresh a failed sign-in', async () => {
      setSession(pair('a', 'refresh-1'))
      const calls = serve(() => json(401, { error: { code: 'unauthorized', message: 'Invalid email or password', details: {} } }))
      const failure = await unwrap(api.POST('/auth/login', { body: { email: 'x@y.z', password: 'wrongpass' } })).catch((error: unknown) => error)
      expect((failure as ApiError).message).toBe('Invalid email or password')
      expect(calls).toHaveLength(1)
      expect(getSession().accessToken).toBe('a')
    })

    it('uses a token that another tab already rotated', async () => {
      setSession(pair('old-access', 'refresh-1'))
      let attempts = 0
      serve((request) => {
        const path = new URL(request.url).pathname
        if (path === '/api/v1/auth/refresh') {
          attempts++
          if (attempts === 1) {
            localStorage.setItem('rentcar.refresh', 'refresh-from-other-tab')
            return json(401, { error: { code: 'unauthorized', message: 'x', details: {} } })
          }
          return json(200, { data: pair('new-access', 'refresh-3') })
        }
        return request.headers.get('Authorization') === 'Bearer new-access' ? json(200, { data: { id: 'u1' } }) : json(401, { error: { code: 'unauthorized', message: 'x', details: {} } })
      })
      expect(await unwrap(api.GET('/me'))).toEqual({ data: { id: 'u1' } })
      expect(attempts).toBe(2)
    })
  })
})

describe('refreshSession', () => {
  it('shares one request between callers', async () => {
    setSession(pair('a', 'refresh-1'))
    let refreshes = 0
    serve(() => {
      refreshes++
      return json(200, { data: pair('b', 'refresh-2') })
    })
    await Promise.all([refreshSession(), refreshSession()])
    expect(refreshes).toBe(1)
  })

  it('reports false without a stored token', async () => {
    expect(await refreshSession()).toBe(false)
  })
})
