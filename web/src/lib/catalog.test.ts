import { parseCatalog } from './catalog'
import { toSearchParams } from './serverData'

const parse = (query: string) => parseCatalog(new URLSearchParams(query))

describe('parseCatalog', () => {
  it('lists everything on page 1, newest first, when there are no filters', () => {
    const result = parse('')
    expect(result.hasDates).toBe(false)
    expect(result.days).toBeNull()
    expect(result.query).toEqual({ sort: 'newest', page: 1, per_page: 12 })
  })

  it('turns a valid rental period into dates and a day count', () => {
    const result = parse('from=2026-12-20&to=2026-12-23')
    expect(result.hasDates).toBe(true)
    expect(result.days).toBe(3)
    expect(result.query).toMatchObject({ from: '2026-12-20', to: '2026-12-23' })
  })

  it.each(['from=2026-12-20', 'to=2026-12-23', 'from=2026-12-23&to=2026-12-20', 'from=2026-12-20&to=2026-12-20', 'from=abc&to=def'])('ignores the dates in %s', (query) => {
    const result = parse(query)
    expect(result.hasDates).toBe(false)
    expect(result.query.from).toBeUndefined()
    expect(result.query.to).toBeUndefined()
  })

  it('keeps only known categories, transmissions and sorts', () => {
    expect(parse('category=city&transmission=automatic&sort=price_asc').query).toMatchObject({ category: 'city', transmission: 'automatic', sort: 'price_asc' })
    const rejected = parse('category=boat&transmission=cvt&sort=random').query
    expect(rejected.category).toBeUndefined()
    expect(rejected.transmission).toBeUndefined()
    expect(rejected.sort).toBe('newest')
  })

  it.each(['0', '-3', '2.5', 'abc', ''])('ignores %p as a number', (value) => {
    const result = parse(`seats_min=${value}&price_max=${value}&page=${value}`)
    expect(result.seatsMin).toBeUndefined()
    expect(result.priceMax).toBeUndefined()
    expect(result.page).toBe(1)
  })

  it('reads whole positive numbers', () => {
    expect(parse('seats_min=5&price_max=400000&page=3').query).toMatchObject({ seats_min: 5, price_max: 400000, page: 3 })
  })
})

describe('toSearchParams', () => {
  it('takes the first value of a repeated parameter and skips missing ones', () => {
    const params = toSearchParams({ a: ['1', '2'], b: '3', c: undefined })
    expect(params.toString()).toBe('a=1&b=3')
  })
})
