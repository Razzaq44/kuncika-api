import { render, renderHook, screen } from '@testing-library/react'
import { BrandProvider } from './BrandContext'
import { useTitle } from './useTitle'
import { Layout } from '../components/Layout'
import { AuthProvider } from '../auth/AuthContext'
import { MemoryRouter } from 'react-router-dom'

describe('the brand name', () => {
  it('is the partner name in the page title', () => {
    renderHook(() => useTitle('Find a car'), { wrapper: ({ children }) => <BrandProvider name="Acme Rentals">{children}</BrandProvider> })
    expect(document.title).toBe('Find a car · Acme Rentals')
  })

  it('falls back to a neutral name when none is set', () => {
    renderHook(() => useTitle('Find a car'))
    expect(document.title).toBe('Find a car · Car rental')
  })

  it('is the name in the header', () => {
    render(
      <MemoryRouter>
        <BrandProvider name="Acme Rentals">
          <AuthProvider>
            <Layout>
              <h1>Page</h1>
            </Layout>
          </AuthProvider>
        </BrandProvider>
      </MemoryRouter>,
    )
    expect(screen.getByRole('link', { name: 'Acme Rentals' })).toHaveAttribute('href', '/')
  })
})
