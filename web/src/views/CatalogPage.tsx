'use client'

import { useSearchParams } from '~nav'
import { listCars } from '../api/queries'
import { Alert } from '../components/Alert'
import { CarCard } from '../components/CarCard'
import { Pager } from '../components/Pager'
import { SelectField, TextField } from '../components/TextField'
import { EmptyState, ErrorState, LoadingState } from '../components/States'
import { categories, parseCatalog, transmissions } from '../lib/catalog'
import { formatDays, formatShortDate, validateRange } from '../lib/dates'
import { categoryLabel, transmissionLabel } from '../lib/labels'
import { useForm } from '../lib/useForm'
import { useResource } from '../lib/useResource'
import { useTitle } from '../lib/useTitle'

type Initial = Awaited<ReturnType<typeof listCars>>

export function CatalogPage({ initial }: { initial?: Initial }) {
  const [params, setParams] = useSearchParams()
  const { from, to, hasDates, days, category, transmission, sort, seatsMin, priceMax, query } = parseCatalog(params)

  useTitle(hasDates ? `Cars free ${formatShortDate(from)} to ${formatShortDate(to)}` : 'Find a car')

  const { state, reload } = useResource((signal) => listCars(query, signal), [params.toString()], initial)

  const form = useForm(
    { from, to, category, transmission, seats_min: seatsMin ? String(seatsMin) : '', price_max: priceMax ? String(priceMax) : '', sort },
    (values) => {
      if (values.from === '' && values.to === '') return {}
      const problems = validateRange({ start: values.from, end: values.to })
      return { from: problems.start, to: problems.end }
    },
  )

  const apply = form.submit((values) => {
    const next = new URLSearchParams()
    for (const [name, value] of Object.entries(values)) {
      if (value !== '' && !(name === 'sort' && value === 'newest')) next.set(name, value)
    }
    setParams(next)
  })

  const hasExtraFilters = Boolean(category || transmission || seatsMin || priceMax || sort !== 'newest')
  const search = hasDates ? `?from=${from}&to=${to}` : ''
  const goToPage = (next: number) => {
    const updated = new URLSearchParams(params)
    if (next > 1) updated.set('page', String(next))
    else updated.delete('page')
    setParams(updated)
  }

  return (
    <div className="stack-large">
      <div className="catalog-head">
        {hasDates ? (
          <h1 className="display" aria-label={`Cars free from ${from} to ${to}`}>
            <span>{formatShortDate(from)}</span>
            <span className="arrow" aria-hidden="true">
              →
            </span>
            <span>{formatShortDate(to)}</span>
          </h1>
        ) : (
          <h1 className="display">Choose your dates</h1>
        )}
        <p className="measure">
          {hasDates && days !== null
            ? `${formatDays(days)}. These cars are free for the whole rental.`
            : 'Pick a pickup and a return date to see the cars that are free. Until then every car is listed, and availability is checked when you choose dates.'}
        </p>
      </div>

      <form onSubmit={apply} noValidate className="stack">
        <p className="muted">Every filter is optional. Choose both dates or neither.</p>
        <div className="filters filters-dates">
          <TextField label="Pickup date" type="date" autoComplete="off" {...form.bind('from')} />
          <TextField label="Return date" type="date" autoComplete="off" {...form.bind('to')} />
        </div>
        <details className="more" open={hasExtraFilters}>
          <summary>More filters</summary>
          <div className="filters">
            <SelectField
              label="Type of car"
              name="category"
              value={form.values.category}
              options={[{ value: '', label: 'Any type' }, ...categories.map((value) => ({ value, label: categoryLabel[value as keyof typeof categoryLabel] }))]}
              onChange={(value) => form.setValue('category', value)}
            />
            <SelectField
              label="Transmission"
              name="transmission"
              value={form.values.transmission}
              options={[{ value: '', label: 'Any transmission' }, ...transmissions.map((value) => ({ value, label: transmissionLabel[value as keyof typeof transmissionLabel] }))]}
              onChange={(value) => form.setValue('transmission', value)}
            />
            <TextField label="Seats, at least" type="number" inputMode="numeric" min="1" {...form.bind('seats_min')} />
            <TextField label="Price per day, at most (Rp)" type="number" inputMode="numeric" min="1" {...form.bind('price_max')} />
            <SelectField
              label="Order by"
              name="sort"
              value={form.values.sort}
              options={[
                { value: 'newest', label: 'Newest first' },
                { value: 'price_asc', label: 'Price, lowest first' },
                { value: 'price_desc', label: 'Price, highest first' },
              ]}
              onChange={(value) => form.setValue('sort', value)}
            />
          </div>
        </details>
        <div className="row">
          <button type="submit" className="btn btn-primary">
            Show cars
          </button>
          <button type="button" className="btn" onClick={() => setParams(new URLSearchParams())}>
            Clear filters
          </button>
        </div>
      </form>

      {params.get('from') && !hasDates && <Alert kind="warning">The dates in the address are not a valid rental period, so they are ignored.</Alert>}

      <section aria-labelledby="results">
        <h2 id="results" className="visually-hidden">
          Cars
        </h2>
        {state.status === 'loading' && <LoadingState label="Looking for cars" />}
        {state.status === 'error' && <ErrorState title="We could not load the cars" error={state.error} onRetry={reload} />}
        {state.status === 'ready' && state.data.data.length === 0 && (
          <EmptyState
            title={hasDates ? 'No car is free on these dates' : 'No car matches these filters'}
            action={
              <button type="button" className="btn" onClick={() => setParams(new URLSearchParams())}>
                Clear the filters
              </button>
            }
          >
            {hasDates ? 'Try other dates, or loosen the filters so more cars qualify.' : 'Loosen a filter, or clear them all to see every car.'}
          </EmptyState>
        )}
        {state.status === 'ready' && state.data.data.length > 0 && (
          <div className="stack">
            <p role="status">
              {state.data.meta.total} {state.data.meta.total === 1 ? 'car' : 'cars'}
              {hasDates ? ' free for these dates' : ''}
            </p>
            <ul className="car-grid">
              {state.data.data.map((car) => (
                <CarCard key={car.id} car={car} days={days} search={search} />
              ))}
            </ul>
            <Pager page={state.data.meta.page} perPage={state.data.meta.per_page} total={state.data.meta.total} onPage={goToPage} />
          </div>
        )}
      </section>
    </div>
  )
}
