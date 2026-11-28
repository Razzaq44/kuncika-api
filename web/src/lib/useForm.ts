import { useState, type FormEvent } from 'react'

export type Errors<K extends string> = Partial<Record<K, string>>

export function useForm<K extends string>(initial: Record<K, string>, validate: (values: Record<K, string>) => Errors<K>) {
  const [values, setValues] = useState(initial)
  const [touched, setTouched] = useState<Partial<Record<K, boolean>>>({})
  const [submitted, setSubmitted] = useState(false)
  const [server, setServer] = useState<Errors<K>>({})
  const problems = validate(values)

  const error = (name: K): string | undefined => server[name] ?? (touched[name] || submitted ? problems[name] : undefined)

  const bind = (name: K) => ({
    name,
    value: values[name],
    error: error(name),
    onChange: (value: string) => {
      setValues((current) => ({ ...current, [name]: value }))
      setServer((current) => {
        const next = { ...current }
        delete next[name]
        return next
      })
    },
    onBlur: () => setTouched((current) => ({ ...current, [name]: true })),
  })

  const submit = (action: (values: Record<K, string>) => Promise<void> | void) => async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = event.currentTarget
    setSubmitted(true)
    if (Object.values(validate(values)).some(Boolean)) {
      setTimeout(() => form.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus(), 0)
      return
    }
    await action(values)
  }

  return { values, bind, submit, setServerErrors: setServer, setValue: (name: K, value: string) => setValues((current) => ({ ...current, [name]: value })) }
}
