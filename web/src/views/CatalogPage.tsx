'use client'

import { useState } from 'react'
import { useSearchParams } from '~nav'
import { listCars } from '../api/queries'
import { Alert } from '../components/Alert'
import { CarCard } from '../components/CarCard'
import { CatalogInfo } from '../components/CatalogInfo'
import { Highlights } from '../components/Highlights'
import { PromoBanner, type Banner } from '../components/PromoBanner'
import { Pager } from '../components/Pager'
import { SelectField, TextField } from '../components/TextField'
import { EmptyState, ErrorState, LoadingState } from '../components/States'
import { categories, parseCatalog, transmissions } from '../lib/catalog'
import type { CatalogSummary } from '../lib/catalogSummary'
import { formatRupiah } from '../lib/money'
import { formatDays, formatShortDate, validateRange } from '../lib/dates'
import { categoryLabel, transmissionLabel } from '../lib/labels'
import { useForm } from '../lib/useForm'
import { useResource } from '../lib/useResource'
import { useTitle } from '../lib/useTitle'

type Initial = Awaited<ReturnType<typeof listCars>>

export function CatalogPage({ initial, summary, banner }: { initial?: Initial; summary?: CatalogSummary; banner?: Banner | null }) {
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

  const [filtersOpen, setFiltersOpen] = useState(Boolean(category || transmission || seatsMin || priceMax || sort !== 'newest'))
  const search = hasDates ? `?from=${from}&to=${to}` : ''
  const goToPage = (next: number) => {
    const updated = new URLSearchParams(params)
    if (next > 1) updated.set('page', String(next))
    else updated.delete('page')
    setParams(updated)
  }

  const chooseCategory = (value: string) => {
    const updated = new URLSearchParams(params)
    updated.delete('page')
    if (value) updated.set('category', value)
    else updated.delete('category')
    form.setValue('category', value)
    setParams(updated)
  }

  return (
    <div className="stack-large">
      {banner && <PromoBanner banner={banner} />}
      <section className="band" aria-labelledby="search-title">
        <div className="band-top">
          <div className="stack-small">
            {hasDates ? (
              <h1 id="search-title" className="band-title" aria-label={`Cars free from ${from} to ${to}`}>
                <span>{formatShortDate(from)}</span>
                <span className="arrow" aria-hidden="true">
                  →
                </span>
                <span>{formatShortDate(to)}</span>
              </h1>
            ) : (
              <h1 id="search-title" className="band-title">
                Choose your dates
              </h1>
            )}
            <p className="band-lead">
              {hasDates && days !== null
                ? `${formatDays(days)}. These cars are free for the whole rental.`
                : 'Pick a pickup and a return date to see the cars that are free. Until then every car is listed, and availability is checked when you choose dates.'}
            </p>
            {summary && summary.total > 0 && summary.fromPrice !== null && (
              <p className="band-fact">
                {summary.total} {summary.total === 1 ? 'car' : 'cars'} from {formatRupiah(summary.fromPrice)} / day
              </p>
            )}
          </div>
          {summary && summary.total > 0 && <Highlights cheapest={summary.cheapest} search={search} />}
          </div>
        <form onSubmit={apply} noValidate className="search-card">
          <p className="muted">Choose both dates or neither.</p>
          <div className="filters">
            <TextField label="Pickup date" type="date" autoComplete="off" {...form.bind('from')} />
            <TextField label="Return date" type="date" autoComplete="off" {...form.bind('to')} />
            <button type="submit" className="btn btn-primary">
              Search cars
            </button>
          </div>
        </form>
      </section>

      {params.get('from') && !hasDates && <Alert kind="warning">The dates in the address are not a valid rental period, so they are ignored.</Alert>}

      <div className="catalog-layout">
        <aside className="filter-panel" aria-label="Filters">
          <button type="button" className="btn filter-toggle" aria-expanded={filtersOpen} aria-controls="filter-body" onClick={() => setFiltersOpen(!filtersOpen)}>
            {filtersOpen ? 'Hide filters' : 'Show filters'}
          </button>
          <form id="filter-body" className="filter-body" data-open={filtersOpen} onSubmit={apply} noValidate>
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
            <div className="row">
              <button type="submit" className="btn">
                Apply filters
              </button>
              <button type="button" className="btn" onClick={() => setParams(new URLSearchParams())}>
                Clear filters
              </button>
            </div>
          </form>
        </aside>

        <section aria-labelledby="results">
          <h2 id="results" className="visually-hidden">
            Cars
          </h2>
          <div className="chips" role="group" aria-label="Type of car">
            <button type="button" className="chip" aria-pressed={category === ''} onClick={() => chooseCategory('')}>
              All types
            </button>
            {categories
              .filter((value) => !summary || summary.categoryCounts[value] > 0 || value === category)
              .map((value) => (
                <button key={value} type="button" className="chip" aria-pressed={category === value} onClick={() => chooseCategory(value)}>
                  {categoryLabel[value as keyof typeof categoryLabel]}
                  {summary ? ` (${summary.categoryCounts[value]})` : ''}
                </button>
              ))}
          </div>
          {state.status === 'loading' && <LoadingState label="Looking for cars" shape="list" />}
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
              <ul className="car-list">
                {state.data.data.map((car) => (
                  <CarCard key={car.id} car={car} days={days} search={search} />
                ))}
              </ul>
              <Pager page={state.data.meta.page} perPage={state.data.meta.per_page} total={state.data.meta.total} onPage={goToPage} />
            </div>
          )}
        </section>
      </div>
      <CatalogInfo />
    </div>
  )
}
