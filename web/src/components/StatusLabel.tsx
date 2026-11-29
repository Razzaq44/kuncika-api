import type { Schemas } from '../api/queries'

type Status = Schemas['BookingStatus']

export const statusText: Record<Status, string> = {
  held: 'Waiting for payment',
  confirmed: 'Confirmed',
  picked_up: 'Picked up',
  returned: 'Returned',
  completed: 'Completed',
  cancelled: 'Cancelled',
  expired: 'Expired',
}

const clock = (
  <>
    <circle cx="12" cy="12" r="9" />
    <path d="M12 7v5l3 2" />
  </>
)
const check = <path d="M5 12l5 5 9-10" />
const cross = <path d="M6 6l12 12M18 6L6 18" />
const slash = (
  <>
    <circle cx="12" cy="12" r="9" />
    <path d="M5.5 5.5l13 13" />
  </>
)

const icons: Record<Status, typeof clock> = {
  held: clock,
  confirmed: check,
  picked_up: check,
  returned: check,
  completed: check,
  cancelled: cross,
  expired: slash,
}

export function StatusLabel({ status }: { status: Status }) {
  return (
    <span className={`status status-${status}`}>
      <svg className="icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
        {icons[status]}
      </svg>
      {statusText[status]}
    </span>
  )
}
