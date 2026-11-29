import type { ReactNode } from 'react'
import type { CarSummary } from '../api/queries'
import { categoryLabel, fuelLabel, transmissionLabel } from '../lib/labels'

function Icon({ children }: { children: ReactNode }) {
  return (
    <svg className="icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
      {children}
    </svg>
  )
}

export function Specs({ car }: { car: CarSummary }) {
  return (
    <ul className="specs" aria-label="Specifications">
      <li>
        <Icon>
          <path d="M5 16V9l2-4h10l2 4v7M3 16h18v3H3zM7 13h.01M17 13h.01" />
        </Icon>
        {categoryLabel[car.category]}
      </li>
      <li>
        <Icon>
          <circle cx="12" cy="7" r="3" />
          <path d="M5 21v-2a5 5 0 0 1 5-5h4a5 5 0 0 1 5 5v2" />
        </Icon>
        {car.seats} seats
      </li>
      <li>
        <Icon>
          <circle cx="12" cy="12" r="3" />
          <path d="M12 2v4M12 18v4M2 12h4M18 12h4" />
        </Icon>
        {transmissionLabel[car.transmission]}
      </li>
      <li>
        <Icon>
          <path d="M12 3s6 6 6 11a6 6 0 0 1-12 0c0-5 6-11 6-11z" />
        </Icon>
        {fuelLabel[car.fuel_type]}
      </li>
    </ul>
  )
}
