import { act, renderHook } from '@testing-library/react'
import type { FormEvent } from 'react'
import { useForm } from './useForm'

function submitEvent(): FormEvent<HTMLFormElement> {
  const form = document.createElement('form')
  return { preventDefault: vi.fn(), currentTarget: form } as unknown as FormEvent<HTMLFormElement>
}

const validate = (values: { name: string; email: string }) => ({
  name: values.name === '' ? 'Enter a name.' : undefined,
  email: values.email.includes('@') ? undefined : 'Enter an email.',
})

describe('useForm', () => {
  it('shows no error before the field is touched or the form is submitted', () => {
    const { result } = renderHook(() => useForm({ name: '', email: '' }, validate))
    expect(result.current.bind('name').error).toBeUndefined()
    expect(result.current.bind('email').error).toBeUndefined()
  })

  it('shows an error after the field loses focus, and only for that field', () => {
    const { result } = renderHook(() => useForm({ name: '', email: '' }, validate))
    act(() => result.current.bind('name').onBlur())
    expect(result.current.bind('name').error).toBe('Enter a name.')
    expect(result.current.bind('email').error).toBeUndefined()
  })

  it('does not validate while typing, and clears the message once the value is valid', () => {
    const { result } = renderHook(() => useForm({ name: '', email: '' }, validate))
    act(() => result.current.bind('name').onBlur())
    act(() => result.current.bind('name').onChange('Budi'))
    expect(result.current.bind('name').error).toBeUndefined()
  })

  it('runs the action when every validator returns undefined (an object with only undefined values is not an error)', async () => {
    const action = vi.fn()
    const { result } = renderHook(() => useForm({ name: 'Budi', email: 'budi@example.com' }, validate))
    await act(async () => {
      await result.current.submit(action)(submitEvent())
    })
    expect(action).toHaveBeenCalledWith({ name: 'Budi', email: 'budi@example.com' })
  })

  it('does not run the action when something is invalid, and then shows every error', async () => {
    const action = vi.fn()
    const { result } = renderHook(() => useForm({ name: '', email: 'x' }, validate))
    await act(async () => {
      await result.current.submit(action)(submitEvent())
    })
    expect(action).not.toHaveBeenCalled()
    expect(result.current.bind('name').error).toBe('Enter a name.')
    expect(result.current.bind('email').error).toBe('Enter an email.')
  })

  it('prevents the browser from submitting the form itself', async () => {
    const event = submitEvent()
    const { result } = renderHook(() => useForm({ name: 'a', email: 'a@b' }, validate))
    await act(async () => {
      await result.current.submit(() => undefined)(event)
    })
    expect(event.preventDefault).toHaveBeenCalled()
  })

  it('shows a server error on a field, keeps what was typed, and clears the error when the field changes', () => {
    const { result } = renderHook(() => useForm({ name: 'Budi', email: 'budi@example.com' }, validate))
    act(() => result.current.setServerErrors({ email: 'That email is taken.' }))
    expect(result.current.bind('email').error).toBe('That email is taken.')
    expect(result.current.values.email).toBe('budi@example.com')
    act(() => result.current.bind('email').onChange('other@example.com'))
    expect(result.current.bind('email').error).toBeUndefined()
    expect(result.current.values.email).toBe('other@example.com')
  })

  it('lets a value be set from outside (a select, a radio)', () => {
    const { result } = renderHook(() => useForm({ name: '', email: '' }, validate))
    act(() => result.current.setValue('name', 'Sari'))
    expect(result.current.values.name).toBe('Sari')
  })
})
