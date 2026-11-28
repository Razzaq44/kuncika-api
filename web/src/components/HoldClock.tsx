'use client'

import { useEffect, useRef, useState } from 'react'
import { formatClock } from '../lib/dates'

function remaining(until: string, now: number): number {
  return Math.max(0, Math.floor((new Date(until).getTime() - now) / 1000))
}

export function formatCountdown(seconds: number): string {
  const minutes = Math.floor(seconds / 60)
  return `${minutes}:${String(seconds % 60).padStart(2, '0')}`
}

export function HoldClock({ until, onExpire }: { until: string; onExpire: () => void }) {
  const [now, setNow] = useState(() => Date.now())
  const fired = useRef(false)
  const left = remaining(until, now)

  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [])

  useEffect(() => {
    if (left === 0 && !fired.current) {
      fired.current = true
      onExpire()
    }
  }, [left, onExpire])

  return (
    <p>
      Held for you until <strong>{formatClock(until)}</strong>
      {left > 0 && (
        <>
          {' '}
          · <span role="timer">{formatCountdown(left)} left</span>
        </>
      )}
    </p>
  )
}
