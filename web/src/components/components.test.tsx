import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ConfirmDialog } from './ConfirmDialog'
import { HoldClock, formatCountdown } from './HoldClock'
import { Pager } from './Pager'
import { StatusLabel, statusText } from './StatusLabel'

afterEach(() => vi.useRealTimers())

describe('formatCountdown', () => {
  it.each([
    [0, '0:00'],
    [5, '0:05'],
    [59, '0:59'],
    [60, '1:00'],
    [905, '15:05'],
  ])('shows %i seconds as %s', (seconds, text) => {
    expect(formatCountdown(seconds)).toBe(text)
  })
})

describe('HoldClock', () => {
  it('counts down every second', async () => {
    vi.useFakeTimers({ now: new Date('2026-11-28T07:00:00Z') })
    render(<HoldClock until="2026-11-28T07:02:00Z" onExpire={() => undefined} />)
    expect(screen.getByRole('timer')).toHaveTextContent('2:00 left')
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000)
    })
    expect(screen.getByRole('timer')).toHaveTextContent('1:57 left')
  })

  it('calls onExpire once when the time runs out and drops the countdown', async () => {
    vi.useFakeTimers({ now: new Date('2026-11-28T07:00:00Z') })
    const onExpire = vi.fn()
    render(<HoldClock until="2026-11-28T07:00:03Z" onExpire={onExpire} />)
    expect(onExpire).not.toHaveBeenCalled()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10000)
    })
    expect(onExpire).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('timer')).not.toBeInTheDocument()
    expect(screen.getByText(/Held for you until/)).toBeInTheDocument()
  })

  it('does not call onExpire again when the page passes a new callback', async () => {
    vi.useFakeTimers({ now: new Date('2026-11-28T07:00:00Z') })
    const first = vi.fn()
    const second = vi.fn()
    const view = render(<HoldClock until="2026-11-28T07:00:02Z" onExpire={first} />)
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000)
    })
    view.rerender(<HoldClock until="2026-11-28T07:00:02Z" onExpire={second} />)
    expect(first).toHaveBeenCalledTimes(1)
    expect(second).not.toHaveBeenCalled()
  })

  it('names the deadline in WIB', () => {
    render(<HoldClock until="2099-01-01T07:32:00Z" onExpire={() => undefined} />)
    expect(screen.getByText('14:32 WIB')).toBeInTheDocument()
  })
})

describe('ConfirmDialog', () => {
  function setup(overrides: Partial<Parameters<typeof ConfirmDialog>[0]> = {}) {
    const onConfirm = vi.fn()
    const onClose = vi.fn()
    const view = render(
      <ConfirmDialog open title="Cancel booking?" confirmLabel="Cancel the booking" keepLabel="Keep the booking" busy={false} onConfirm={onConfirm} onClose={onClose} {...overrides}>
        <p>Nothing is charged.</p>
      </ConfirmDialog>,
    )
    return { onConfirm, onClose, view }
  }

  it('opens as a modal with a name and the explanation', () => {
    setup()
    expect(screen.getByRole('dialog', { name: 'Cancel booking?' })).toBeInTheDocument()
    expect(screen.getByText('Nothing is charged.')).toBeInTheDocument()
  })

  it('stays closed until asked', () => {
    setup({ open: false })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('confirms with the named button and keeps with the other', async () => {
    const { onConfirm, onClose } = setup()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel the booking' }))
    expect(onConfirm).toHaveBeenCalledTimes(1)
    await userEvent.click(screen.getByRole('button', { name: 'Keep the booking' }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('disables both buttons while the action runs', () => {
    setup({ busy: true })
    expect(screen.getByRole('button', { name: 'Working…' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Keep the booking' })).toBeDisabled()
  })

  it('closes on Escape unless it is busy', async () => {
    const { onClose } = setup()
    screen.getByRole('dialog').dispatchEvent(new Event('cancel', { cancelable: true }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('ignores Escape while busy', () => {
    const { onClose } = setup({ busy: true })
    screen.getByRole('dialog').dispatchEvent(new Event('cancel', { cancelable: true }))
    expect(onClose).not.toHaveBeenCalled()
  })

  it('closes the native dialog when open turns false', () => {
    const { view } = setup()
    view.rerender(
      <ConfirmDialog open={false} title="Cancel booking?" confirmLabel="Cancel the booking" keepLabel="Keep the booking" busy={false} onConfirm={() => undefined} onClose={() => undefined}>
        <p>Nothing is charged.</p>
      </ConfirmDialog>,
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})

describe('Pager', () => {
  it('is not shown when everything fits on one page', () => {
    const { container } = render(<Pager page={1} perPage={10} total={10} onPage={() => undefined} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('shows where the customer is and disables Previous on the first page', () => {
    render(<Pager page={1} perPage={10} total={25} onPage={() => undefined} />)
    expect(screen.getByText('Page 1 of 3')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Previous page' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Next page' })).toBeEnabled()
  })

  it('disables Next on the last page', () => {
    render(<Pager page={3} perPage={10} total={25} onPage={() => undefined} />)
    expect(screen.getByRole('button', { name: 'Next page' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Previous page' })).toBeEnabled()
  })

  it('asks for the neighbouring page', async () => {
    const onPage = vi.fn()
    render(<Pager page={2} perPage={10} total={25} onPage={onPage} />)
    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
    await userEvent.click(screen.getByRole('button', { name: 'Previous page' }))
    expect(onPage.mock.calls).toEqual([[3], [1]])
  })

  it('counts a partial last page', () => {
    render(<Pager page={1} perPage={10} total={11} onPage={() => undefined} />)
    expect(screen.getByText('Page 1 of 2')).toBeInTheDocument()
  })
})

describe('StatusLabel', () => {
  it.each(Object.entries(statusText))('shows %s as words', (status, text) => {
    render(<StatusLabel status={status as keyof typeof statusText} />)
    expect(screen.getByText(text)).toHaveClass(`status-${status}`)
  })
})
