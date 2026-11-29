import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { addDays, today } from '../lib/dates'
import { car, list } from '../test/data'
import { apiError, mockApi, renderApp, resetApp } from '../test/helpers'
import { CatalogPage } from './CatalogPage'

afterEach(resetApp)

const start = addDays(today(), 20)
const end = addDays(today(), 23)

describe('the catalog', () => {
  it('lists the cars with their daily price and a link to each', async () => {
    mockApi({ 'GET /cars': list([car(), car({ id: 'c2', slug: 'toyota-agya-2023', brand: 'Toyota', model: 'Agya', thumbnail_url: 'https://img.example/agya.jpg', daily_rate: 300000 })]) })
    renderApp(<CatalogPage />)
    expect(await screen.findByRole('heading', { name: 'Honda Brio 2023' })).toBeInTheDocument()
    expect(screen.getByText('Rp 350.000 / day')).toBeInTheDocument()
    expect(screen.getByText('2 cars')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Honda Brio 2023/ })).toHaveAttribute('href', '/cars/honda-brio-2023')
    expect(screen.getByText('No photo yet')).toBeInTheDocument()
    expect(document.querySelector('img[src="https://img.example/agya.jpg"]')).toHaveAttribute('alt', '')
  })

  it('makes the chosen dates the headline and asks the API for cars free in that range', async () => {
    const calls = mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />, { route: `/?from=${start}&to=${end}` })
    expect(await screen.findByRole('heading', { level: 1 })).toHaveAccessibleName(`Cars free from ${start} to ${end}`)
    expect(screen.getByText(/3 days\. These cars are free/)).toBeInTheDocument()
    await screen.findByText('Honda Brio 2023')
    expect(calls[0].search).toContain(`from=${start}`)
    expect(calls[0].search).toContain(`to=${end}`)
    expect(screen.getByText('Rp 1.050.000 for 3 days')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Honda Brio/ })).toHaveAttribute('href', `/cars/honda-brio-2023?from=${start}&to=${end}`)
    expect(screen.getByText('1 car free for these dates')).toBeInTheDocument()
  })

  it('asks for dates when none are chosen and says availability is not checked yet', async () => {
    const calls = mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Choose your dates' })).toBeInTheDocument()
    expect(screen.getByText(/Until then every car is listed/)).toBeInTheDocument()
    await screen.findByText('Honda Brio 2023')
    expect(calls[0].search).not.toContain('from=')
  })

  it('ignores dates in the address that are not a rental period and says so', async () => {
    const calls = mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />, { route: '/?from=2020-01-01&to=2020-01-05' })
    expect(await screen.findByText(/ignored/)).toBeInTheDocument()
    await screen.findByText('Honda Brio 2023')
    expect(calls[0].search).not.toContain('from=')
  })

  it('tells the visitor what to do when no car is free, and offers to clear the filters', async () => {
    mockApi({ 'GET /cars': list([]) })
    renderApp(<CatalogPage />, { route: `/?from=${start}&to=${end}` })
    expect(await screen.findByRole('heading', { name: 'No car is free on these dates' })).toBeInTheDocument()
    expect(screen.getByText(/Try other dates/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Clear the filters' })).toBeInTheDocument()
  })

  it('says which filter combination found nothing when no dates are chosen', async () => {
    mockApi({ 'GET /cars': list([]) })
    renderApp(<CatalogPage />, { route: '/?category=luxury' })
    expect(await screen.findByRole('heading', { name: 'No car matches these filters' })).toBeInTheDocument()
  })

  it('shows what failed and lets the visitor try again', async () => {
    let attempts = 0
    mockApi({ 'GET /cars': () => (++attempts === 1 ? apiError(500, 'internal', 'boom') : new Response(JSON.stringify(list([car()])), { status: 200 })) })
    renderApp(<CatalogPage />)
    const alert = await screen.findByRole('alert')
    expect(within(alert).getByText('We could not load the cars')).toBeInTheDocument()
    expect(alert).toHaveTextContent('Something went wrong on our side')
    expect(alert).not.toHaveTextContent('boom')
    await userEvent.click(within(alert).getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('Honda Brio 2023')).toBeInTheDocument()
  })

  it('shows a loading message while the cars arrive', () => {
    mockApi({ 'GET /cars': () => new Promise<Response>(() => undefined) as unknown as Response })
    renderApp(<CatalogPage />)
    expect(screen.getByRole('status')).toHaveTextContent('Looking for cars')
  })

  it('keeps the filters folded on a narrow screen until one is in use', async () => {
    mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />)
    await screen.findByText('Honda Brio 2023')
    expect(screen.getByRole('button', { name: /^(Show|Hide) filters$/ })).toHaveAttribute('aria-expanded', 'false')
    expect(document.getElementById('filter-body')).toHaveAttribute('data-open', 'false')
  })

  it('opens the filters when one is set in the address and sends it to the API', async () => {
    const calls = mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />, { route: '/?category=suv&transmission=manual&seats_min=7&price_max=900000&sort=price_asc' })
    await screen.findByText('Honda Brio 2023')
    expect(screen.getByRole('button', { name: /^(Show|Hide) filters$/ })).toHaveAttribute('aria-expanded', 'true')
    for (const part of ['category=suv', 'transmission=manual', 'seats_min=7', 'price_max=900000', 'sort=price_asc']) expect(calls[0].search).toContain(part)
    expect(screen.getByRole('button', { name: 'SUV' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByLabelText('Seats, at least')).toHaveValue(7)
  })

  it('opens and closes the folded filters with the Filters button', async () => {
    mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />)
    await screen.findByText('Honda Brio 2023')
    await userEvent.click(screen.getByRole('button', { name: /^(Show|Hide) filters$/ }))
    expect(screen.getByRole('button', { name: /^(Show|Hide) filters$/ })).toHaveAttribute('aria-expanded', 'true')
    expect(document.getElementById('filter-body')).toHaveAttribute('data-open', 'true')
    await userEvent.click(screen.getByRole('button', { name: /^(Show|Hide) filters$/ }))
    expect(document.getElementById('filter-body')).toHaveAttribute('data-open', 'false')
  })

  it('applies the filters together with the dates from either form', async () => {
    const calls = mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />)
    await screen.findByText('Honda Brio 2023')
    await userEvent.selectOptions(screen.getByLabelText('Transmission'), 'manual')
    await userEvent.click(screen.getByRole('button', { name: 'Apply filters' }))
    await waitFor(() => expect(calls.at(-1)?.search).toContain('transmission=manual'))
  })

  describe('with the summary the server loads', () => {
    const cheapest = car({ id: 'c9', slug: 'toyota-agya-2023', brand: 'Toyota', model: 'Agya', daily_rate: 300000 })
    const summary = { total: 5, fromPrice: 300000, categoryCounts: { city: 2, suv: 3, mpv: 0, sedan: 0, luxury: 0, van: 0, pickup: 0 }, cheapest }

    it('says how many cars there are and from what price', async () => {
      mockApi({ 'GET /cars': list([car()]) })
      renderApp(<CatalogPage summary={summary} />)
      expect(await screen.findByText('5 cars from Rp 300.000 / day')).toBeInTheDocument()
    })

    it('says "1 car" in the singular', async () => {
      mockApi({ 'GET /cars': list([car()]) })
      renderApp(<CatalogPage summary={{ ...summary, total: 1 }} />)
      expect(await screen.findByText('1 car from Rp 300.000 / day')).toBeInTheDocument()
    })

    it('says nothing about a price when no car matches', async () => {
      mockApi({ 'GET /cars': list([]) })
      renderApp(<CatalogPage summary={{ total: 0, fromPrice: null, categoryCounts: {}, cheapest: null }} />)
      await screen.findByRole('heading', { name: 'No car matches these filters' })
      expect(screen.queryByText(/from Rp/)).not.toBeInTheDocument()
    })

    it('highlights the lowest rate as a link that keeps the chosen dates', async () => {
      mockApi({ 'GET /cars': list([car()]) })
      renderApp(<CatalogPage summary={summary} />, { route: `/?from=${start}&to=${end}` })
      const tiles = within(await screen.findByRole('list', { name: 'Highlights' }))
      const lowest = tiles.getByRole('link', { name: /Lowest daily rate/ })
      expect(lowest).toHaveTextContent('Toyota Agya 2023')
      expect(lowest).toHaveTextContent('Rp 300.000 / day')
      expect(lowest).toHaveAttribute('href', `/cars/toyota-agya-2023?from=${start}&to=${end}`)
      expect(tiles.getAllByRole('link')).toHaveLength(1)
    })

    it('shows no highlights when nothing matches', async () => {
      mockApi({ 'GET /cars': list([]) })
      renderApp(<CatalogPage summary={{ total: 0, fromPrice: null, categoryCounts: {}, cheapest: null }} />)
      await screen.findByRole('heading', { name: 'No car matches these filters' })
      expect(screen.queryByRole('list', { name: 'Highlights' })).not.toBeInTheDocument()
    })

    it('shows a chip with the count for each type that has cars, and hides the empty ones', async () => {
      mockApi({ 'GET /cars': list([car()]) })
      renderApp(<CatalogPage summary={summary} />)
      await screen.findByText('Honda Brio 2023')
      const group = screen.getByRole('group', { name: 'Type of car' })
      expect(within(group).getByRole('button', { name: 'All types' })).toHaveAttribute('aria-pressed', 'true')
      expect(within(group).getByRole('button', { name: 'City car (2)' })).toBeInTheDocument()
      expect(within(group).getByRole('button', { name: 'SUV (3)' })).toBeInTheDocument()
      expect(within(group).queryByRole('button', { name: /^MPV/ })).not.toBeInTheDocument()
    })
  })

  it('shows the promotion banner the partner set, above the search', async () => {
    mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage banner={{ title: 'Year-end rates', text: 'Book early.', link: '/', link_label: 'See cars' }} />)
    const heading = await screen.findByRole('heading', { name: 'Year-end rates' })
    const search = screen.getByRole('heading', { level: 1 })
    expect(heading.compareDocumentPosition(search) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('shows no banner when the partner has none', async () => {
    mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage banner={null} />)
    await screen.findByText('Honda Brio 2023')
    expect(document.querySelector('.promo')).toBeNull()
  })

  it('filters by type with a chip and keeps the chosen dates', async () => {
    const calls = mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />, { route: `/?from=${start}&to=${end}&page=2` })
    await screen.findByText('Honda Brio 2023')
    await userEvent.click(screen.getByRole('button', { name: 'SUV' }))
    await waitFor(() => expect(calls.at(-1)?.search).toContain('category=suv'))
    expect(calls.at(-1)?.search).toContain(`from=${start}`)
    expect(calls.at(-1)?.search).not.toContain('page=2')
    expect(screen.getByRole('button', { name: 'SUV' })).toHaveAttribute('aria-pressed', 'true')
    await userEvent.click(screen.getByRole('button', { name: 'All types' }))
    await waitFor(() => expect(calls.at(-1)?.search).not.toContain('category='))
  })

  it('explains how booking works and why to book, without numbers it cannot back up', async () => {
    mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />)
    await screen.findByText('Honda Brio 2023')
    expect(screen.getByRole('heading', { name: 'How it works' })).toBeInTheDocument()
    expect(screen.getAllByRole('listitem').some((item) => item.textContent?.includes('Choose your dates'))).toBe(true)
    expect(screen.getByRole('heading', { name: 'Why book here' })).toBeInTheDocument()
    expect(screen.getByText('The return day is not charged.', { exact: false })).toBeInTheDocument()
    expect(screen.queryByText(/\d+ minutes/)).not.toBeInTheDocument()
  })

  it('gives each car its specifications with a text label for every icon', async () => {
    mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />)
    await screen.findByText('Honda Brio 2023')
    const specs = screen.getByRole('list', { name: 'Specifications' })
    for (const text of ['City car', '5 seats', 'Automatic', 'Petrol']) expect(within(specs).getByText(text)).toBeInTheDocument()
    expect(specs.querySelectorAll('svg[aria-hidden="true"]')).toHaveLength(4)
  })

  it('ignores values that are not in the lists the API accepts', async () => {
    const calls = mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />, { route: '/?category=boat&transmission=cvt&seats_min=-3&price_max=abc&sort=random&page=0' })
    await screen.findByText('Honda Brio 2023')
    for (const part of ['category=', 'transmission=', 'seats_min=', 'price_max=']) expect(calls[0].search).not.toContain(part)
    expect(calls[0].search).toContain('sort=newest')
    expect(calls[0].search).toContain('page=1')
  })

  it('searches again with the chosen dates when the form is submitted', async () => {
    const calls = mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />)
    await screen.findByText('Honda Brio 2023')
    await userEvent.type(screen.getByLabelText('Pickup date'), start)
    await userEvent.type(screen.getByLabelText('Return date'), end)
    await userEvent.click(screen.getByRole('button', { name: 'Search cars' }))
    await waitFor(() => expect(calls.at(-1)?.search).toContain(`from=${start}`))
    expect(calls.at(-1)?.search).toContain(`to=${end}`)
    expect(await screen.findByRole('heading', { level: 1 })).toHaveAccessibleName(`Cars free from ${start} to ${end}`)
  })

  it('does not search when the return date is before the pickup date and explains why', async () => {
    const calls = mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />)
    await screen.findByText('Honda Brio 2023')
    const before = calls.length
    await userEvent.type(screen.getByLabelText('Pickup date'), end)
    await userEvent.type(screen.getByLabelText('Return date'), start)
    await userEvent.click(screen.getByRole('button', { name: 'Search cars' }))
    expect(await screen.findByText('The return date must be after the pickup date.')).toBeInTheDocument()
    expect(calls.length).toBe(before)
  })

  it('asks for the second date when only one is given', async () => {
    mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />)
    await screen.findByText('Honda Brio 2023')
    await userEvent.type(screen.getByLabelText('Pickup date'), start)
    await userEvent.click(screen.getByRole('button', { name: 'Search cars' }))
    expect(await screen.findByText('Choose a return date.')).toBeInTheDocument()
  })

  it('clears every filter', async () => {
    const calls = mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />, { route: `/?from=${start}&to=${end}&category=suv` })
    await screen.findByText('Honda Brio 2023')
    await userEvent.click(screen.getByRole('button', { name: 'Clear filters' }))
    await waitFor(() => expect(calls.at(-1)?.search).not.toContain('from='))
    expect(await screen.findByRole('heading', { level: 1, name: 'Choose your dates' })).toBeInTheDocument()
  })

  it('pages through the results', async () => {
    const calls = mockApi({ 'GET /cars': (request: Request) => new Response(JSON.stringify(list([car()], { total: 30, page: new URL(request.url).searchParams.get('page') === '2' ? 2 : 1 })), { status: 200 }) })
    renderApp(<CatalogPage />)
    await screen.findByText('Page 1 of 3')
    expect(screen.getByRole('button', { name: 'Previous page' })).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
    await screen.findByText('Page 2 of 3')
    expect(calls.at(-1)?.search).toContain('page=2')
    expect(screen.getByRole('button', { name: 'Previous page' })).toBeEnabled()
  })

  it('does not show pages when everything fits on one', async () => {
    mockApi({ 'GET /cars': list([car()]) })
    renderApp(<CatalogPage />)
    await screen.findByText('Honda Brio 2023')
    expect(screen.queryByRole('navigation', { name: 'Pages' })).not.toBeInTheDocument()
  })
})
