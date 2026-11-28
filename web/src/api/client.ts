import createClient, { type Middleware } from 'openapi-fetch'
import { ApiError, asApiError, toApiError } from './errors'
import type { paths } from './schema'
import { clearSession, getRefreshToken, getSession, setSession, type TokenPair } from './session'

const apiPath = '/api/v1'
const unrefreshable = ['/auth/login', '/auth/register', '/auth/refresh', '/auth/logout', '/auth/forgot-password', '/auth/reset-password', '/auth/verify-email']

let refreshing: Promise<boolean> | null = null

type Exchange = { pair: TokenPair | null; rejected: boolean }

async function exchange(refreshToken: string): Promise<Exchange> {
  const response = await globalThis.fetch(`${apiPath}/auth/refresh`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ refresh_token: refreshToken }),
  })
  if (!response.ok) return { pair: null, rejected: response.status === 400 || response.status === 401 }
  const body = (await response.json()) as { data: TokenPair }
  return { pair: body.data, rejected: false }
}

async function refreshOnce(): Promise<boolean> {
  const used = getRefreshToken()
  if (!used) return false
  try {
    let result = await exchange(used)
    if (!result.pair) {
      const rotated = getRefreshToken()
      if (rotated && rotated !== used) result = await exchange(rotated)
    }
    if (!result.pair) {
      if (result.rejected) clearSession()
      return false
    }
    setSession(result.pair)
    return true
  } catch {
    return false
  }
}

export function refreshSession(): Promise<boolean> {
  refreshing ??= refreshOnce().finally(() => {
    refreshing = null
  })
  return refreshing
}

const originals = new WeakMap<Request, Request>()

const middleware: Middleware = {
  onRequest({ request }) {
    originals.set(request, request.clone())
    const { accessToken } = getSession()
    if (accessToken && !request.headers.has('Authorization')) request.headers.set('Authorization', `Bearer ${accessToken}`)
    return request
  },
  async onResponse({ request, response }) {
    const path = new URL(request.url, 'http://localhost').pathname.replace(apiPath, '')
    if (response.status !== 401 || unrefreshable.includes(path) || !getRefreshToken()) return response
    if (!(await refreshSession())) return response
    const retry = originals.get(request)
    if (!retry) return response
    retry.headers.set('Authorization', `Bearer ${getSession().accessToken}`)
    return globalThis.fetch(retry)
  },
}

const origin = typeof window === 'undefined' ? (process.env.API_URL ?? 'http://localhost:8080') : globalThis.location.origin
export const api = createClient<paths>({ baseUrl: `${origin}${apiPath}`, fetch: (request) => globalThis.fetch(request) })
api.use(middleware)

type Result<T> = { data?: T; error?: unknown; response: Response }

export async function unwrap<T>(pending: Promise<Result<T>>): Promise<T> {
  let result: Result<T>
  try {
    result = await pending
  } catch (error) {
    throw asApiError(error)
  }
  if (result.error !== undefined || result.data === undefined) {
    if (result.response.status === 204 || (result.response.ok && result.data === undefined)) return undefined as T
    throw toApiError(result.response.status, result.error)
  }
  return result.data
}

export { ApiError }
