import type { Schemas } from '../api/queries'

export const categoryLabel: Record<Schemas['CarCategory'], string> = { city: 'City car', sedan: 'Sedan', suv: 'SUV', mpv: 'MPV', luxury: 'Luxury' }
export const transmissionLabel: Record<Schemas['Transmission'], string> = { manual: 'Manual', automatic: 'Automatic' }
export const fuelLabel: Record<Schemas['FuelType'], string> = { petrol: 'Petrol', diesel: 'Diesel', electric: 'Electric', hybrid: 'Hybrid' }
