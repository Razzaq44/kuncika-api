import type { components } from '../api/schema'
import { setSession } from '../api/session'

type Schemas = components['schemas']

export function car(overrides: Partial<Schemas['CarSummary']> = {}): Schemas['CarSummary'] {
  return {
    id: 'c1', slug: 'honda-brio-2023', brand: 'Honda', model: 'Brio', year: 2023, category: 'city', transmission: 'automatic', seats: 5,
    fuel_type: 'petrol', daily_rate: 350000, driver_daily_fee: 150000, thumbnail_url: null, ...overrides,
  }
}

export function carDetail(overrides: Partial<Schemas['CarDetail']> = {}): Schemas['CarDetail'] {
  return { ...car(), description: 'Economical automatic hatchback.', photos: [], ...overrides }
}

export function list<T>(data: T[], meta: Partial<Schemas['Meta']> = {}) {
  return { data, meta: { page: 1, per_page: 12, total: data.length, ...meta } }
}

export function booking(overrides: Partial<Schemas['BookingDetail']> = {}): Schemas['BookingDetail'] {
  return {
    id: 'b1', code: 'RC-20261128-ABMLHR', status: 'held', car_id: 'c1', driver_id: null, rental_type: 'self_drive',
    start_date: '2026-12-20', end_date: '2026-12-23', days: 3, daily_rate: 350000, driver_daily_fee: 150000, total_amount: 1050000,
    hold_expires_at: new Date(Date.now() + 14 * 60 * 1000).toISOString(), created_at: '2026-11-28T07:00:00Z',
    car: { slug: 'honda-brio-2023', brand: 'Honda', model: 'Brio' }, driver: null, payment: null,
    events: [{ from_status: null, to_status: 'held', note: null, created_at: '2026-11-28T07:00:00Z' }], ...overrides,
  }
}

export function signIn(overrides: Partial<Schemas['User']> = {}) {
  const user: Schemas['User'] = { id: 'u1', email: 'budi@example.com', full_name: 'Budi Santoso', phone: null, role: 'customer', email_verified: true, ...overrides }
  setSession({ access_token: 'access-1', refresh_token: 'refresh-1', expires_in: 900, user })
  return user
}
