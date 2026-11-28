'use client'

import NextLink from 'next/link'
import { useParams as useNextParams, usePathname, useRouter, useSearchParams as useNextSearchParams } from 'next/navigation'
import { useCallback, useEffect, useMemo, type ComponentProps } from 'react'

type LinkProps = Omit<ComponentProps<typeof NextLink>, 'href'> & { to: string }

export function Link({ to, ...rest }: LinkProps) {
  return <NextLink href={to} {...rest} />
}

export function useNavigate() {
  const router = useRouter()
  return useCallback((to: string, options?: { replace?: boolean }) => (options?.replace ? router.replace(to) : router.push(to)), [router])
}

export function useLocation() {
  const pathname = usePathname()
  const search = useNextSearchParams().toString()
  return useMemo(() => ({ pathname, search: search ? `?${search}` : '' }), [pathname, search])
}

export function useSearchParams(): [URLSearchParams, (next: URLSearchParams) => void] {
  const pathname = usePathname()
  const router = useRouter()
  const current = useNextSearchParams()
  const params = useMemo(() => new URLSearchParams(current.toString()), [current])
  const set = useCallback(
    (next: URLSearchParams) => {
      const query = next.toString()
      router.push(query ? `${pathname}?${query}` : pathname)
    },
    [pathname, router],
  )
  return [params, set]
}

export function useParams(): Record<string, string | undefined> {
  const params = useNextParams()
  return Object.fromEntries(Object.entries(params).map(([name, value]) => [name, Array.isArray(value) ? value.join('/') : value]))
}

export function Navigate({ to, replace }: { to: string; replace?: boolean }) {
  const navigate = useNavigate()
  useEffect(() => navigate(to, { replace }), [navigate, to, replace])
  return null
}
