export const siteUrl: string = (process.env.SITE_URL ?? 'http://localhost:3000').replace(/\/$/, '')
export const siteName: string = process.env.BRAND_NAME || 'Car rental'
