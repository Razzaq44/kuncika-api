const businessZone = 'Asia/Jakarta'
const dayMs = 24 * 60 * 60 * 1000

export type DateRange = { start: string; end: string }

const dateParts = new Intl.DateTimeFormat('en-CA', { timeZone: businessZone, year: 'numeric', month: '2-digit', day: '2-digit' })
const clock = new Intl.DateTimeFormat('en-GB', { timeZone: businessZone, hour: '2-digit', minute: '2-digit', hour12: false })
const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

function toUtc(date: string): number {
  const [year, month, day] = date.split('-').map(Number)
  return Date.UTC(year, month - 1, day)
}

export function isDate(text: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(text)) return false
  const [year, month, day] = text.split('-').map(Number)
  const parsed = new Date(Date.UTC(year, month - 1, day))
  return parsed.getUTCFullYear() === year && parsed.getUTCMonth() === month - 1 && parsed.getUTCDate() === day
}

export function today(now: Date = new Date()): string {
  return dateParts.format(now)
}

export function addDays(date: string, days: number): string {
  return new Date(toUtc(date) + days * dayMs).toISOString().slice(0, 10)
}

export function daysBetween(start: string, end: string): number {
  return Math.round((toUtc(end) - toUtc(start)) / dayMs)
}

export function formatDate(date: string): string {
  const [year, month, day] = date.split('-').map(Number)
  return `${day} ${months[month - 1]} ${year}`
}

export function formatShortDate(date: string): string {
  const [, month, day] = date.split('-').map(Number)
  return `${day} ${months[month - 1]}`
}

export function formatClock(iso: string): string {
  return `${clock.format(new Date(iso))} WIB`
}

export function formatDays(count: number): string {
  return count === 1 ? '1 day' : `${count} days`
}

export function overlaps(range: DateRange, others: { start_date: string; end_date: string }[]): boolean {
  return others.some((other) => range.start < other.end_date && other.start_date < range.end)
}

export type RangeErrors = { start?: string; end?: string }

export function validateRange(range: DateRange, now: Date = new Date()): RangeErrors {
  const errors: RangeErrors = {}
  if (!range.start) errors.start = 'Choose a pickup date.'
  else if (!isDate(range.start)) errors.start = 'Enter the pickup date as day, month and year.'
  else if (range.start < today(now)) errors.start = 'The pickup date cannot be in the past.'

  if (!range.end) errors.end = 'Choose a return date.'
  else if (!isDate(range.end)) errors.end = 'Enter the return date as day, month and year.'
  else if (!errors.start && range.end <= range.start) errors.end = 'The return date must be after the pickup date.'
  return errors
}

const dateTimeParts = new Intl.DateTimeFormat('en-CA', { timeZone: businessZone, year: 'numeric', month: '2-digit', day: '2-digit' })

export function formatDateTime(iso: string): string {
  const moment = new Date(iso)
  return `${formatDate(dateTimeParts.format(moment))}, ${formatClock(iso)}`
}
