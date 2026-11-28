import { useEffect, useRef } from 'react'
import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { brandName } from '../lib/brand'

export function Layout() {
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
            <NavLink to="/" end>
              Cars
            </NavLink>
            {user && (
              <>
                <NavLink to="/bookings">My bookings</NavLink>
                <NavLink to="/account">Account</NavLink>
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
                <NavLink to="/login">Sign in</NavLink>
                <NavLink to="/register">Create account</NavLink>
              </>
            )}
          </nav>
        </div>
      </header>
      <main id="main" className="page">
        <Outlet />
      </main>
      <footer className="footer">
        <p>Prices are in Indonesian rupiah. Times are in WIB (Western Indonesia Time).</p>
      </footer>
    </>
  )
}
