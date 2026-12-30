"use client"

import { GeoCredit } from "@/components/fugu/geo-credit"
import { Flag } from "@/components/ui/flag"
import { countryFlag, countryName } from "@/lib/adapters"
import { cn } from "@/lib/utils"
import type { FuguCountry } from "@/services/fugu.service"

const count = (n: number, one: string, many: string) =>
  `${n.toLocaleString()} ${n === 1 ? one : many}`

/** Where the addresses are, which says little about who is behind them. */
export function FuguCountries({
  countries,
  selected,
  onSelect,
  className,
}: {
  countries: FuguCountry[]
  selected?: string
  onSelect: (country?: string) => void
  className?: string
}) {
  const most = Math.max(...countries.map(({ events }) => events))
  return (
    <section
      aria-labelledby="fugu-countries"
      className={cn(
        "tk-enter flex shrink-0 flex-col border border-border bg-card p-5",
        className
      )}
    >
      <h2 id="fugu-countries" className="text-sm font-medium text-foreground">
        Top source countries
      </h2>
      <ul className="-mx-2 mt-2 flex-1">
        {countries.map(({ country, events, addresses }) => (
          <li key={country}>
            <button
              type="button"
              aria-pressed={country === selected}
              onClick={() =>
                onSelect(country === selected ? undefined : country)
              }
              className={cn(
                "w-full px-2 py-1.5 text-left text-xs hover:bg-muted max-sm:min-h-11",
                country === selected && "bg-muted"
              )}
            >
              <span className="flex items-center gap-2">
                <Flag
                  src={countryFlag(country)}
                  alt=""
                  width={18}
                  height={12}
                />
                <span className="min-w-0 flex-1 truncate text-foreground">
                  {countryName(country)}
                </span>
                <span className="text-muted-foreground tabular-nums">
                  {count(events, "event", "events")},{" "}
                  {count(addresses, "IP", "IPs")}
                </span>
              </span>
              <span
                aria-hidden="true"
                className="mt-1 block h-1 min-w-0.5 bg-foreground/60"
                style={{ width: `${(events / most) * 100}%` }}
              />
            </button>
          </li>
        ))}
      </ul>
      <p className="mt-2">
        <GeoCredit />
      </p>
    </section>
  )
}
