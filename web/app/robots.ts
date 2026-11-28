import type { MetadataRoute } from 'next'
import { siteUrl } from '../src/lib/site'

export default function robots(): MetadataRoute.Robots {
  return {
    rules: { userAgent: '*', allow: '/', disallow: ['/api/', '/bookings', '/account', '/login', '/register', '/forgot-password', '/reset-password', '/verify-email'] },
    sitemap: `${siteUrl}/sitemap.xml`,
  }
}
