import type { CarQuery } from '../api/queries'
import { daysBetween, validateRange } from './dates'
import { categoryLabel, transmissionLabel } from './labels'

export const perPage = 12
export const categories = Object.keys(categoryLabel)
export const transmissions = Object.keys(transmissionLabel)
export const sorts = ['newest', 'price_asc', 'price_desc']

type Reader = { get(name: string): string | null }

function positive(value: string | null): number | undefined {
  const number = Number(value)
  return value !== null && Number.isInteger(number) && number > 0 ? number : undefined
}

export function parseCatalog(params: Reader) {
  const from = params.get('from') ?? ''
  const to = params.get('to') ?? ''
  const hasDates = from !== '' && to !== '' && Object.keys(validateRange({ start: from, end: to })).length === 0
  const days = hasDates ? daysBetween(from, to) : null
  const page = positive(params.get('page')) ?? 1
  const category = categories.includes(params.get('category') ?? '') ? params.get('category')! : ''
  const transmission = transmissions.includes(params.get('transmission') ?? '') ? params.get('transmission')! : ''
  const sort = sorts.includes(params.get('sort') ?? '') ? params.get('sort')! : 'newest'
  const seatsMin = positive(params.get('seats_min'))
  const priceMax = positive(params.get('price_max'))
  const query: CarQuery = {
    ...(hasDates ? { from, to } : {}),
    ...(category ? { category: category as CarQuery['category'] } : {}),
    ...(transmission ? { transmission: transmission as CarQuery['transmission'] } : {}),
    ...(seatsMin ? { seats_min: seatsMin } : {}),
    ...(priceMax ? { price_max: priceMax } : {}),
    sort: sort as CarQuery['sort'],
    page,
    per_page: perPage,
  }
  return { from, to, hasDates, days, page, category, transmission, sort, seatsMin, priceMax, query }
}
