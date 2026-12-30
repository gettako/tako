"use client"

import * as React from "react"
import {
  ArrowClockwiseIcon,
  MagnifyingGlassIcon,
  ShieldCheckIcon,
} from "@phosphor-icons/react"

import { CtiKey } from "@/components/fugu/cti-key"
import { FuguCountries } from "@/components/fugu/fugu-countries"
import { FuguEventTable } from "@/components/fugu/fugu-event-table"
import {
  FuguHoursChart,
  type FuguPeriod,
} from "@/components/fugu/fugu-hours-chart"
import { FuguRetention } from "@/components/fugu/fugu-retention"
import { PageHeader } from "@/components/layout/page-header"
import { Button } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { FilterBar } from "@/components/ui/filter-bar"
import { LoadError } from "@/components/ui/load-error"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { usePlatformData } from "@/context/platform-data-context"
import { useFuguCountries, useFuguEvents, useFuguHours } from "@/hooks/use-fugu"
import { isAdminRole } from "@/lib/roles"
import type { FuguResult } from "@/services/fugu.service"

const RESULTS: { value: FuguResult | "all"; label: string }[] = [
  { value: "all", label: "All results" },
  { value: "blocked", label: "Blocked" },
  { value: "banned", label: "Banned" },
  { value: "passed", label: "Passed" },
]

/** The requests Fugu caught, from all services. */
export function FuguEventsView({ tabs }: { tabs?: React.ReactNode }) {
  const { services, projects, currentUser } = usePlatformData()
  const [service, setService] = React.useState("all")
  const [result, setResult] = React.useState<FuguResult | "all">("all")
  const [typed, setTyped] = React.useState("")

  // The server searches all events, so it is asked once the typing stops.
  const [search, setSearch] = React.useState("")
  React.useEffect(() => {
    const timer = setTimeout(() => setSearch(typed.trim()), 300)
    return () => clearTimeout(timer)
  }, [typed])

  const [country, setCountry] = React.useState<string>()
  const anywhere = {
    service: service === "all" ? undefined : service,
    result: result === "all" ? undefined : result,
    search: search || undefined,
  }
  const filters = { ...anywhere, country }
  const isFiltered = Object.values(filters).some(Boolean)
  const query = useFuguEvents(filters)
  const [period, setPeriod] = React.useState<FuguPeriod>("1")
  const hours = useFuguHours(filters, Number(period))
  // All countries stay in view when one is chosen.
  const countries = useFuguCountries(anywhere, Number(period))
  const events = query.data?.pages.flat() ?? []

  const projectNames = new Map(projects.map((p) => [p.id, p.name]))
  const serviceOptions = [
    { value: "all", label: "All services" },
    ...services
      .filter((s) => !s.databaseType)
      .map((s) => ({
        value: s.id,
        label: s.name,
        description: projectNames.get(s.projectId),
      })),
  ]

  const reset = () => {
    setService("all")
    setResult("all")
    setTyped("")
    setSearch("")
    setCountry(undefined)
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title="Fugu WAF"
        description="Requests that Fugu caught, from all services."
        primary={{
          label: "Refresh",
          icon: ArrowClockwiseIcon,
          iconClassName: query.isRefetching ? "animate-spin" : undefined,
          variant: "outline",
          onClick: () => {
            void query.refetch()
            void hours.refetch()
            void countries.refetch()
          },
          disabled: query.isFetching,
        }}
      />

      {tabs}

      <FilterBar
        searchLabel="Search by IP, address or rule"
        search={typed}
        onSearch={setTyped}
        activeCount={
          [service, result].filter((value) => value !== "all").length
        }
        end={
          (isFiltered || typed.trim()) && (
            <Button
              type="button"
              variant="ghost"
              onClick={reset}
              className="max-md:hidden"
            >
              Reset
            </Button>
          )
        }
      >
        <SearchableSelect
          aria-label="Filter by service"
          value={service}
          onChange={setService}
          options={serviceOptions}
          className="w-44"
        />
        <SearchableSelect
          aria-label="Filter by result"
          value={result}
          onChange={(value) => setResult(value as FuguResult | "all")}
          options={RESULTS}
          className="w-36"
        />
      </FilterBar>

      <LoadError what="the requests" query={query} />
      <LoadError what="the chart" query={hours} />
      <LoadError what="the countries" query={countries} />

      {hours.data && events.length > 0 && (
        <div className="flex flex-col gap-6 lg:flex-row">
          <div className="min-w-0 flex-1 [&>section]:h-full">
            <FuguHoursChart
              hours={hours.data}
              until={hours.dataUpdatedAt}
              period={period}
              onPeriod={setPeriod}
            />
          </div>
          {countries.data && countries.data.length > 0 && (
            <FuguCountries
              countries={countries.data}
              selected={country}
              onSelect={setCountry}
              className="lg:w-80"
            />
          )}
        </div>
      )}

      {query.isPending ? (
        <p className="border border-border bg-card p-5 text-xs text-muted-foreground">
          Loading...
        </p>
      ) : events.length > 0 ? (
        <div className="tk-enter border border-border bg-card">
          <FuguEventTable
            events={events}
            filters={filters}
            showService
            onSearch={setTyped}
          />
        </div>
      ) : query.error ? null : isFiltered ? (
        <EmptyState
          icon={MagnifyingGlassIcon}
          title="No matching requests"
          description="No caught request matches these filters."
          actionLabel="Clear filters"
          onAction={reset}
        />
      ) : (
        <EmptyState
          icon={ShieldCheckIcon}
          title="No attacks recorded"
          description="Turn Fugu on for a service, in its Fugu tab. Requests that match a rule appear here."
        />
      )}

      {query.hasNextPage && (
        <div className="text-center">
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="max-sm:min-h-11"
            disabled={query.isFetchingNextPage}
            onClick={() => void query.fetchNextPage()}
          >
            {query.isFetchingNextPage ? "Loading..." : "Show older"}
          </Button>
        </div>
      )}

      {isAdminRole(currentUser.role) && (
        <div className="flex flex-wrap items-start justify-between gap-x-8 gap-y-6">
          <CtiKey />
          <FuguRetention />
        </div>
      )}
    </div>
  )
}
