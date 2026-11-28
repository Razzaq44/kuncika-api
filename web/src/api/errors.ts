export type FieldErrors = Record<string, string>

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields: FieldErrors

  constructor(status: number, code: string, message: string, fields: FieldErrors = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
  }
}

const friendly: Record<string, string> = {
  internal: 'Something went wrong on our side. Try again in a moment.',
  rate_limited: 'Too many attempts. Wait a minute and try again.',
  payment_unavailable: 'Payments are not available right now. Try again later.',
  payment_provider_error: 'The payment provider did not respond. Try again in a moment.',
  verification_unavailable: 'We could not confirm the payment yet. Try again in a moment.',
  hold_expired: 'The payment window has ended, so this booking was released. You can book the car again.',
  hold_limit_reached: 'You already have several unpaid bookings. Pay or cancel one before booking another car.',
  email_not_verified: 'Verify your email address before booking. We sent you a link when you registered.',
  invalid_token: 'This link is invalid, expired or already used.',
  network: 'We could not reach the server. Check your connection and try again.',
  payload_too_large: 'That request is too large to send.',
}

export function toApiError(status: number, body: unknown): ApiError {
  const error = (body as { error?: { code?: unknown; message?: unknown; details?: unknown } } | null)?.error
  const code = typeof error?.code === 'string' ? error.code : 'unknown'
  const message = friendly[code] ?? (typeof error?.message === 'string' && error.message !== '' ? error.message : 'Something went wrong. Try again.')
  const fields: FieldErrors = {}
  if (error?.details && typeof error.details === 'object') {
    for (const [field, problem] of Object.entries(error.details as Record<string, unknown>)) {
      if (typeof problem === 'string') fields[field] = problem
    }
  }
  return new ApiError(status, code, message, fields)
}

export function networkError(): ApiError {
  return new ApiError(0, 'network', friendly.network)
}

export function asApiError(error: unknown): ApiError {
  if (error instanceof ApiError) return error
  if (error instanceof DOMException && error.name === 'AbortError') throw error
  return networkError()
}

const fieldMessages: Record<string, string> = {
  required: 'This field is required.',
  email: 'Enter a valid email address.',
  min: 'This is too short.',
  max: 'This is too long.',
  gte: 'This is too small.',
  lte: 'This is too large.',
  oneof: 'Choose one of the listed options.',
  datetime: 'Enter a valid date.',
}

export function describeField(problem: string): string {
  return fieldMessages[problem] ?? problem
}
