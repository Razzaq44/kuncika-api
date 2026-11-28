import { cache } from 'react'
import { asApiError } from '../api/errors'
import { getCar } from '../api/queries'

export const loadCar = cache(async (slug: string) => {
  try {
    return { car: (await getCar(slug)).data }
  } catch (error) {
    return { missing: asApiError(error).status === 404 }
  }
})

export function toSearchParams(raw: Record<string, string | string[] | undefined>): URLSearchParams {
  const params = new URLSearchParams()
  for (const [name, value] of Object.entries(raw)) {
    const first = Array.isArray(value) ? value[0] : value
    if (first !== undefined) params.set(name, first)
  }
  return params
}
