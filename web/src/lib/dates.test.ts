import { addDays, daysBetween, formatClock, formatDate, formatDateTime, formatDays, formatShortDate, isDate, overlaps, today, validateRange } from './dates'

describe('dates', () => {
  it('recognises real calendar dates only', () => {
    for (const good of ['2026-12-20', '2028-02-29', '2026-01-01']) expect(isDate(good)).toBe(true)
    for (const bad of ['', '2026-13-01', '2026-02-30', '2027-02-29', '20-12-2026', '2026-1-1', 'soon']) expect(isDate(bad)).toBe(false)
  })

  it('uses the Jakarta calendar day for today', () => {
    expect(today(new Date('2026-11-28T16:59:59Z'))).toBe('2026-11-28')
    expect(today(new Date('2026-11-28T17:00:00Z'))).toBe('2026-11-29')
  })

  it('adds days across month and year ends', () => {
    expect(addDays('2026-12-30', 3)).toBe('2027-01-02')
    expect(addDays('2026-03-01', -1)).toBe('2026-02-28')
    expect(addDays('2026-12-20', 0)).toBe('2026-12-20')
  })

  it('counts nights, not days, between two dates', () => {
    expect(daysBetween('2026-12-20', '2026-12-23')).toBe(3)
    expect(daysBetween('2026-12-31', '2027-01-01')).toBe(1)
    expect(daysBetween('2026-12-20', '2026-12-20')).toBe(0)
  })

  it('formats dates and days in plain English', () => {
    expect(formatDate('2026-12-02')).toBe('2 Dec 2026')
    expect(formatShortDate('2026-01-31')).toBe('31 Jan')
    expect(formatDays(1)).toBe('1 day')
    expect(formatDays(3)).toBe('3 days')
  })

  it('shows clock times in WIB', () => {
    expect(formatClock('2026-11-28T07:32:00Z')).toBe('14:32 WIB')
    expect(formatClock('2026-11-28T17:05:00Z')).toBe('00:05 WIB')
  })

  it('shows a date and time in WIB, including after midnight', () => {
    expect(formatDateTime('2026-11-28T07:32:00Z')).toBe('28 Nov 2026, 14:32 WIB')
    expect(formatDateTime('2026-11-28T17:05:00Z')).toBe('29 Nov 2026, 00:05 WIB')
  })

  it('treats the return day as free (half-open ranges)', () => {
    const busy = [{ start_date: '2026-12-20', end_date: '2026-12-23' }]
    expect(overlaps({ start: '2026-12-23', end: '2026-12-25' }, busy)).toBe(false)
    expect(overlaps({ start: '2026-12-18', end: '2026-12-20' }, busy)).toBe(false)
    expect(overlaps({ start: '2026-12-22', end: '2026-12-24' }, busy)).toBe(true)
    expect(overlaps({ start: '2026-12-19', end: '2026-12-21' }, busy)).toBe(true)
    expect(overlaps({ start: '2026-12-21', end: '2026-12-22' }, busy)).toBe(true)
    expect(overlaps({ start: '2026-12-01', end: '2026-12-30' }, busy)).toBe(true)
    expect(overlaps({ start: '2026-12-20', end: '2026-12-21' }, [])).toBe(false)
  })

  describe('validateRange', () => {
    const now = new Date('2026-11-28T03:00:00Z')

    it('accepts a future range', () => {
      expect(validateRange({ start: '2026-12-01', end: '2026-12-04' }, now)).toEqual({})
    })

    it('accepts today as the pickup date', () => {
      expect(validateRange({ start: '2026-11-28', end: '2026-11-29' }, now)).toEqual({})
    })

    it('asks for both dates', () => {
      expect(validateRange({ start: '', end: '' }, now)).toEqual({ start: 'Choose a pickup date.', end: 'Choose a return date.' })
    })

    it('rejects a pickup in the past', () => {
      expect(validateRange({ start: '2026-11-27', end: '2026-11-30' }, now).start).toBe('The pickup date cannot be in the past.')
    })

    it('rejects a return that is not after the pickup', () => {
      expect(validateRange({ start: '2026-12-05', end: '2026-12-05' }, now).end).toBe('The return date must be after the pickup date.')
      expect(validateRange({ start: '2026-12-05', end: '2026-12-01' }, now).end).toBe('The return date must be after the pickup date.')
    })

    it('rejects text that is not a date', () => {
      expect(validateRange({ start: 'tomorrow', end: '2026-12-01' }, now).start).toBe('Enter the pickup date as day, month and year.')
      expect(validateRange({ start: '2026-12-01', end: '2026-02-30' }, now).end).toBe('Enter the return date as day, month and year.')
    })

    it('does not compare the return with a pickup that is already invalid', () => {
      expect(validateRange({ start: '2026-11-20', end: '2026-11-21' }, now)).toEqual({ start: 'The pickup date cannot be in the past.' })
    })
  })
})
