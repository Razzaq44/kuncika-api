import { ApiError, asApiError, describeField, toApiError } from './errors'

describe('toApiError', () => {
  it('reads the code, a plain message and the field details from the API envelope', () => {
    const error = toApiError(400, { error: { code: 'invalid_request', message: 'The request data is invalid', details: { end_date: 'must be after start_date', count: 3 } } })
    expect(error).toBeInstanceOf(ApiError)
    expect(error.status).toBe(400)
    expect(error.code).toBe('invalid_request')
    expect(error.message).toBe('The request data is invalid')
    expect(error.fields).toEqual({ end_date: 'must be after start_date' })
  })

  it('replaces technical codes with plain language', () => {
    expect(toApiError(429, { error: { code: 'rate_limited', message: 'Too many requests, try again later' } }).message).toBe('Too many attempts. Wait a minute and try again.')
    expect(toApiError(403, { error: { code: 'email_not_verified', message: 'x' } }).message).toContain('Verify your email address')
    expect(toApiError(410, { error: { code: 'hold_expired', message: 'x' } }).message).toContain('payment window has ended')
    expect(toApiError(500, { error: { code: 'internal', message: 'boom' } }).message).not.toContain('boom')
  })

  it('keeps the API message when it is already plain', () => {
    expect(toApiError(409, { error: { code: 'car_unavailable', message: 'The car is not available on those dates' } }).message).toBe('The car is not available on those dates')
  })

  it('copes with a body that is not an error envelope', () => {
    for (const body of [null, undefined, '', 'oops', {}, { error: null }, { error: { code: 5 } }]) {
      const error = toApiError(502, body)
      expect(error.code).toBe('unknown')
      expect(error.message).toBe('Something went wrong. Try again.')
    }
  })
})

describe('asApiError', () => {
  it('turns a failed fetch into a network error', () => {
    const error = asApiError(new TypeError('Failed to fetch'))
    expect(error.code).toBe('network')
    expect(error.message).toContain('could not reach the server')
  })

  it('passes an API error through', () => {
    const original = new ApiError(404, 'not_found', 'Resource not found')
    expect(asApiError(original)).toBe(original)
  })

  it('rethrows an abort so a cancelled request is not shown as a failure', () => {
    expect(() => asApiError(new DOMException('aborted', 'AbortError'))).toThrow()
  })
})

describe('describeField', () => {
  it('turns validator tags into sentences and leaves sentences alone', () => {
    expect(describeField('required')).toBe('This field is required.')
    expect(describeField('email')).toBe('Enter a valid email address.')
    expect(describeField('rental length is limited to 14 days')).toBe('rental length is limited to 14 days')
  })
})
