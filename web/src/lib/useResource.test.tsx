import { act, renderHook, waitFor } from '@testing-library/react'
import { useResource } from './useResource'

describe('useResource with data from the server', () => {
  it('starts ready and does not fetch on mount', () => {
    const load = vi.fn().mockResolvedValue('fresh')
    const { result } = renderHook(() => useResource(load, ['a'], 'from-server'))
    expect(result.current.state).toEqual({ status: 'ready', data: 'from-server' })
    expect(load).not.toHaveBeenCalled()
  })

  it('fetches when the inputs change afterwards', async () => {
    const load = vi.fn().mockResolvedValue('fresh')
    const { result, rerender } = renderHook(({ key }) => useResource(load, [key], 'from-server'), { initialProps: { key: 'a' } })
    rerender({ key: 'b' })
    await waitFor(() => expect(result.current.state).toEqual({ status: 'ready', data: 'fresh' }))
    expect(load).toHaveBeenCalledTimes(1)
  })

  it('fetches on reload', async () => {
    const load = vi.fn().mockResolvedValue('fresh')
    const { result } = renderHook(() => useResource(load, ['a'], 'from-server'))
    act(() => result.current.reload())
    await waitFor(() => expect(result.current.state).toEqual({ status: 'ready', data: 'fresh' }))
    expect(load).toHaveBeenCalledTimes(1)
  })

  it('still loads on mount when there is no server data', async () => {
    const load = vi.fn().mockResolvedValue('fresh')
    const { result } = renderHook(() => useResource(load, ['a']))
    expect(result.current.state.status).toBe('loading')
    await waitFor(() => expect(result.current.state).toEqual({ status: 'ready', data: 'fresh' }))
  })
})
