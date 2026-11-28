import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError, asApiError } from '../api/errors'

export type Resource<T> = { status: 'loading' } | { status: 'ready'; data: T } | { status: 'error'; error: ApiError }

export function useResource<T>(load: (signal: AbortSignal) => Promise<T>, deps: readonly unknown[], initial?: T): { state: Resource<T>; reload: () => void; refresh: () => void } {
  const [state, setState] = useState<Resource<T>>(initial === undefined ? { status: 'loading' } : { status: 'ready', data: initial })
  const [version, setVersion] = useState(0)
  const quiet = useRef(false)
  const skipFirst = useRef(initial !== undefined)

  useEffect(() => {
    if (skipFirst.current) {
      skipFirst.current = false
      return
    }
    const controller = new AbortController()
    if (!quiet.current) setState({ status: 'loading' })
    quiet.current = false
    load(controller.signal).then(
      (data) => {
        if (!controller.signal.aborted) setState({ status: 'ready', data })
      },
      (error: unknown) => {
        if (!controller.signal.aborted) setState({ status: 'error', error: asApiError(error) })
      },
    )
    return () => controller.abort()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, version])

  const reload = useCallback(() => setVersion((current) => current + 1), [])
  const refresh = useCallback(() => {
    quiet.current = true
    setVersion((current) => current + 1)
  }, [])
  return { state, reload, refresh }
}
