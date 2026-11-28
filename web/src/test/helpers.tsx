import { render } from '@testing-library/react'
import type { ReactElement } from 'react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { AuthProvider } from '../auth/AuthContext'
import { clearSession } from '../api/session'

export type Handler = (request: Request) => Response | Promise<Response> | undefined

export function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

export function apiError(status: number, code: string, message: string, details: Record<string, string> = {}): Response {
  return json(status, { error: { code, message, details } })
}

export type Call = { method: string; path: string; search: string; body: unknown; auth: string | null }

export function mockApi(routes: Record<string, Handler | Response | unknown>) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string, init?: RequestInit) => {
      const request = input instanceof Request ? input : new Request(new URL(input, 'http://localhost'), init)
      const url = new URL(request.url)
      const path = url.pathname.replace('/api/v1', '')
      const text = await request.clone().text()
      calls.push({ method: request.method, path, search: url.search, body: text ? JSON.parse(text) : undefined, auth: request.headers.get('Authorization') })
      const handler = routes[`${request.method} ${path}`]
      if (handler === undefined) return apiError(404, 'not_found', `No route ${request.method} ${path}`)
      if (typeof handler === 'function') return (handler as Handler)(request) ?? apiError(500, 'internal', 'no response')
      if (handler instanceof Response) return handler.clone()
      return json(200, handler)
    }),
  )
  return calls
}

export function renderApp(ui: ReactElement, { route = '/', path = '*', extra }: { route?: string; path?: string; extra?: ReactElement } = {}) {
  return render(
    <MemoryRouter initialEntries={[route]}>
      <AuthProvider>
        <Routes>
          <Route path={path} element={ui} />
          {extra}
        </Routes>
      </AuthProvider>
    </MemoryRouter>,
  )
}

export function resetApp() {
  vi.unstubAllGlobals()
  clearSession()
}
