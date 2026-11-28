import type { components } from '../api/schema'

export type RentalType = components['schemas']['RentalType']

export type Price = {
  days: number
  rentalSubtotal: number
  driverSubtotal: number
  total: number
}

export function priceOf(days: number, dailyRate: number, driverDailyFee: number, rentalType: RentalType): Price {
  const rentalSubtotal = days * dailyRate
  const driverSubtotal = rentalType === 'with_driver' ? days * driverDailyFee : 0
  return { days, rentalSubtotal, driverSubtotal, total: rentalSubtotal + driverSubtotal }
}

export const rentalTypeLabel: Record<RentalType, string> = {
  self_drive: 'Self-drive',
  with_driver: 'With a driver',
}
