import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { PromoBanner } from './PromoBanner'

const banner = { title: 'Year-end rates', text: 'Book before 20 December.', link: '/?category=suv', link_label: 'See SUVs' }

function show(overrides: Partial<typeof banner> = {}) {
  return render(
    <MemoryRouter>
      <PromoBanner banner={{ ...banner, ...overrides }} />
    </MemoryRouter>,
  )
}

describe('PromoBanner', () => {
  it('shows the headline and the text', () => {
    show()
    expect(screen.getByRole('heading', { name: 'Year-end rates' })).toBeInTheDocument()
    expect(screen.getByText('Book before 20 December.')).toBeInTheDocument()
  })

  it('links to a page on this site without leaving it', () => {
    show()
    const link = screen.getByRole('link', { name: 'See SUVs' })
    expect(link).toHaveAttribute('href', '/?category=suv')
    expect(link).not.toHaveAttribute('rel')
  })

  it('opens an outside address safely', () => {
    show({ link: 'https://example.com/promo' })
    const link = screen.getByRole('link', { name: 'See SUVs' })
    expect(link).toHaveAttribute('href', 'https://example.com/promo')
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
  })

  it('uses a neutral label when the partner gave none', () => {
    show({ link_label: '' })
    expect(screen.getByRole('link', { name: 'See details' })).toBeInTheDocument()
  })

  it('has no button when there is no link, and no paragraph when there is no text', () => {
    show({ link: '', text: '' })
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Year-end rates' }).parentElement?.querySelector('p')).toBeNull()
  })
})
