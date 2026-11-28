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

export function StatusLabel({ status }: { status: Status }) {
  return <span className={`status status-${status}`}>{statusText[status]}</span>
}
