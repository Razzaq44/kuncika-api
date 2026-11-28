import type { NextConfig } from 'next'

const apiUrl = process.env.API_URL ?? 'http://localhost:8080'

const config: NextConfig = {
  output: 'standalone',
  poweredByHeader: false,
  async rewrites() {
    return [
      { source: '/api/:path*', destination: `${apiUrl}/api/:path*` },
      { source: '/healthz', destination: `${apiUrl}/healthz` },
    ]
  },
}

export default config
