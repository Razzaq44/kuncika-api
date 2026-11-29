import { api, unwrap } from './client'
import type { components, paths } from './schema'

export type Schemas = components['schemas']
export type CarSummary = Schemas['CarSummary']
export type CarDetail = Schemas['CarDetail']
export type Booking = Schemas['Booking']
export type BookingListItem = Schemas['BookingListItem']
export type BookingDetail = Schemas['BookingDetail']
export type CarQuery = NonNullable<paths['/cars']['get']['parameters']['query']>
export type BookingQuery = NonNullable<paths['/bookings']['get']['parameters']['query']>

export const listCars = (query: CarQuery, signal?: AbortSignal) => unwrap(api.GET('/cars', { params: { query }, signal }))

export const getCar = (slug: string, signal?: AbortSignal) => unwrap(api.GET('/cars/{slug}', { params: { path: { slug } }, signal }))

export const getAvailability = (slug: string, from: string, to: string, signal?: AbortSignal) =>
  unwrap(api.GET('/cars/{slug}/availability', { params: { path: { slug }, query: { from, to } }, signal }))

export const createBooking = (body: Schemas['CreateBookingRequest'], idempotencyKey: string) =>
  unwrap(api.POST('/bookings', { body, params: { header: { 'Idempotency-Key': idempotencyKey } } }))

export const listBookings = (query: BookingQuery, signal?: AbortSignal) => unwrap(api.GET('/bookings', { params: { query }, signal }))

export const getBooking = (id: string, signal?: AbortSignal) => unwrap(api.GET('/bookings/{id}', { params: { path: { id } }, signal }))

export const cancelBooking = (id: string) => unwrap(api.POST('/bookings/{id}/cancel', { params: { path: { id } } }))

export const payBooking = (id: string) => unwrap(api.POST('/bookings/{id}/pay', { params: { path: { id } } }))

export const login = (email: string, password: string) => unwrap(api.POST('/auth/login', { body: { email, password } }))

export const register = (body: Schemas['RegisterRequest']) => unwrap(api.POST('/auth/register', { body }))

export const logout = (refreshToken: string) => unwrap(api.POST('/auth/logout', { body: { refresh_token: refreshToken } }))

export const forgotPassword = (email: string) => unwrap(api.POST('/auth/forgot-password', { body: { email } }))

export const resetPassword = (token: string, newPassword: string) => unwrap(api.POST('/auth/reset-password', { body: { token, new_password: newPassword } }))

export const verifyEmail = (token: string) => unwrap(api.POST('/auth/verify-email', { body: { token } }))

export const resendVerification = () => unwrap(api.POST('/auth/resend-verification'))

export const getMe = (signal?: AbortSignal) => unwrap(api.GET('/me', { signal }))

export const updateMe = (body: Schemas['UpdateProfileRequest']) => unwrap(api.PATCH('/me', { body }))

export const changePassword = (currentPassword: string, newPassword: string) =>
  unwrap(api.POST('/me/password', { body: { current_password: currentPassword, new_password: newPassword } }))

export const getStorefront = (signal?: AbortSignal) => unwrap(api.GET('/storefront', { signal }))
