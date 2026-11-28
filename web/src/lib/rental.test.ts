import { priceOf } from './rental'

describe('priceOf', () => {
  it('multiplies days by the daily rate for a self-drive rental', () => {
    expect(priceOf(3, 350000, 150000, 'self_drive')).toEqual({ days: 3, rentalSubtotal: 1050000, driverSubtotal: 0, total: 1050000 })
  })

  it('adds the driver fee for every day when a driver is requested', () => {
    expect(priceOf(3, 350000, 150000, 'with_driver')).toEqual({ days: 3, rentalSubtotal: 1050000, driverSubtotal: 450000, total: 1500000 })
  })

  it('matches the amount the API charges for the rental in the API tests (2 days, 350000 + 150000)', () => {
    expect(priceOf(2, 350000, 150000, 'with_driver').total).toBe(1000000)
  })

  it('handles one day and a free driver', () => {
    expect(priceOf(1, 100000, 0, 'with_driver').total).toBe(100000)
  })
})
