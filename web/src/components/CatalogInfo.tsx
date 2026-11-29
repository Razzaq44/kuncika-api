import type { ReactNode } from 'react'

function Icon({ children }: { children: ReactNode }) {
  return (
    <svg className="icon icon-large" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
      {children}
    </svg>
  )
}

const reasons = [
  {
    title: 'Clear prices',
    text: 'You see days × the daily rate before you book. The return day is not charged.',
    icon: <path d="M4 7h16M4 12h16M4 17h10" />,
  },
  {
    title: 'The car is held while you pay',
    text: 'Once you book, the car is kept for you for a limited time, shown as a clock on your booking.',
    icon: (
      <>
        <circle cx="12" cy="12" r="9" />
        <path d="M12 7v5l3 2" />
      </>
    ),
  },
  {
    title: 'Pay online',
    text: 'Pay through Midtrans. Your booking is confirmed as soon as the payment arrives.',
    icon: (
      <>
        <rect x="3" y="6" width="18" height="12" rx="2" />
        <path d="M3 10h18" />
      </>
    ),
  },
  {
    title: 'Cancel online',
    text: 'Cancel from My bookings. A refund, if one applies, depends on how close the pickup date is.',
    icon: <path d="M6 6l12 12M18 6L6 18" />,
  },
]

const steps = [
  { title: 'Choose your dates', text: 'Pick a pickup and a return date to see only the cars that are free.' },
  { title: 'Book a car', text: 'Create an account, verify your email, and book. The car is held for you.' },
  { title: 'Pay and pick up', text: 'Pay online and keep your booking code. You show it at pickup.' },
]

export function CatalogInfo() {
  return (
    <div className="stack-large">
      <section className="stack" aria-labelledby="how">
        <h2 id="how">How it works</h2>
        <ol className="steps">
          {steps.map((step, index) => (
            <li key={step.title} className="step">
              <span className="step-number" aria-hidden="true">
                {index + 1}
              </span>
              <div className="stack-small">
                <h3>{step.title}</h3>
                <p className="muted">{step.text}</p>
              </div>
            </li>
          ))}
        </ol>
      </section>
      <section className="stack" aria-labelledby="why">
        <h2 id="why">Why book here</h2>
        <ul className="reasons">
          {reasons.map((reason) => (
            <li key={reason.title} className="reason">
              <Icon>{reason.icon}</Icon>
              <div className="stack-small">
                <h3>{reason.title}</h3>
                <p className="muted">{reason.text}</p>
              </div>
            </li>
          ))}
        </ul>
      </section>
    </div>
  )
}
