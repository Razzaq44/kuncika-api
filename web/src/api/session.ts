import type { components } from './schema'

export type User = components['schemas']['User']
export type TokenPair = components['schemas']['TokenPair']

const refreshKey = 'rentcar.refresh'

type Session = { accessToken: string | null; user: User | null }

let session: Session = { accessToken: null, user: null }
const listeners = new Set<() => void>()

function emit(next: Session) {
  session = next
  listeners.forEach((listener) => listener())
}

export function getSession(): Session {
  return session
}

export function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function getRefreshToken(): string | null {
  try {
    return localStorage.getItem(refreshKey)
  } catch {
    return null
  }
}

export function setSession(pair: TokenPair): void {
  try {
    localStorage.setItem(refreshKey, pair.refresh_token)
  } catch {
    // The session still works for this page load when storage is blocked.
  }
  emit({ accessToken: pair.access_token, user: pair.user })
}

export function setUser(user: User): void {
  emit({ ...session, user })
}

export function clearSession(): void {
  try {
    localStorage.removeItem(refreshKey)
  } catch {
    // Nothing to remove when storage is blocked.
  }
  emit({ accessToken: null, user: null })
}
