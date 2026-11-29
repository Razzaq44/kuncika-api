'use client'

import { useEffect, useRef, type ReactNode } from 'react'
import { Link, useLocation, useNavigate } from '~nav'
import { useAuth } from '../auth/AuthContext'
import { useBrand } from '../lib/BrandContext'

function NavItem({ to, end, children }: { to: string; end?: boolean; children: ReactNode }) {
  const { pathname } = useLocation()
  const active = end ? pathname === to : pathname === to || pathname.startsWith(`${to}/`)
  return (
    <Link to={to} className={active ? 'active' : undefined} aria-current={active ? 'page' : undefined}>
      {children}
    </Link>
  )
}

export function Layout({ children }: { children: ReactNode }) {
  const brandName = useBrand()
  const { user, restoring, logout } = useAuth()
  const location = useLocation()
  const navigate = useNavigate()
  const first = useRef(true)

  useEffect(() => {
    if (first.current) {
      first.current = false
      return
    }
    const heading = document.querySelector<HTMLElement>('main h1')
    if (heading) {
      heading.setAttribute('tabindex', '-1')
      heading.focus()
    }
  }, [location.pathname])

  return (
    <>
      <a className="skip-link" href="#main">
        Skip to the content
      </a>
      <header className="shell-header">
        <div className="shell-bar">
          <Link className="brand" to="/">
            {brandName}
          </Link>
          <nav className="nav" aria-label="Main">
            <NavItem to="/" end>
              Cars
            </NavItem>
            {user && (
              <>
                <NavItem to="/bookings">My bookings</NavItem>
                <NavItem to="/account">Account</NavItem>
                <button
                  type="button"
                  onClick={async () => {
                    await logout()
                    navigate('/')
                  }}
                >
                  Sign out
                </button>
              </>
            )}
            {!user && !restoring && (
              <>
                <NavItem to="/login">Sign in</NavItem>
                <NavItem to="/register">Create account</NavItem>
              </>
            )}
          </nav>
        </div>
      </header>
      <main id="main" className="page">
        {children}
      </main>
      <footer className="footer">
        <div className="footer-inner">
          <p>Prices are in Indonesian rupiah. Times are in WIB (Western Indonesia Time).</p>
        </div>
      </footer>
    </>
  )
}
