"use client"

import * as React from "react"
import { Popover } from "@base-ui/react/popover"
import { FunnelSimpleIcon, MagnifyingGlassIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { cn } from "@/lib/utils"

/**
 * The search and the filters of a list, in one line. Below `md` the filters
 * move behind one button, which shows how many of them are on.
 */
export function FilterBar({
  searchLabel,
  search,
  onSearch,
  activeCount = 0,
  result,
  children,
  end,
  size = "default",
  className,
}: {
  searchLabel: string
  search: string
  onSearch: (value: string) => void
  /** How many filters are not at their default. */
  activeCount?: number
  /** How much is left, such as "3 of 9". Only while something is filtered. */
  result?: string
  /** The filters, each with its own width. */
  children?: React.ReactNode
  /** Controls that stay in the line on every screen. */
  end?: React.ReactNode
  size?: "default" | "sm"
  className?: string
}) {
  const hasFilters = React.Children.toArray(children).length > 0
  return (
    <div className={cn("flex min-w-0 items-center gap-2", className)}>
      <div className="relative min-w-0 flex-1 md:max-w-sm">
        <MagnifyingGlassIcon className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
        <Input
          size={size}
          type="search"
          placeholder="Search..."
          aria-label={searchLabel}
          value={search}
          onChange={(e) => onSearch(e.target.value)}
          className="border-border pl-8"
        />
      </div>

      {hasFilters && (
        <>
          <div className="hidden shrink-0 items-center gap-2 md:flex [&_[role=combobox]:not([aria-expanded=true])]:border-border">
            {children}
          </div>
          <Popover.Root>
            <Popover.Trigger
              render={
                <Button variant="outline" size={size} className="md:hidden" />
              }
            >
              <FunnelSimpleIcon />
              Filter
              {activeCount > 0 && (
                <span className="text-muted-foreground tabular-nums">
                  {activeCount}
                </span>
              )}
            </Popover.Trigger>
            <Popover.Portal>
              <Popover.Positioner
                align="end"
                sideOffset={4}
                collisionPadding={12}
                className="z-50 md:hidden"
              >
                <Popover.Popup
                  aria-label="Filters"
                  className="w-72 max-w-[calc(100vw-1.5rem)] space-y-2 rounded-xl border border-border bg-popover p-3 text-popover-foreground shadow-lg outline-none [&>*]:w-full"
                >
                  {children}
                </Popover.Popup>
              </Popover.Positioner>
            </Popover.Portal>
          </Popover.Root>
        </>
      )}

      {result && (
        <span
          role="status"
          className="hidden shrink-0 text-xs text-muted-foreground tabular-nums md:inline"
        >
          {result}
        </span>
      )}

      {end && (
        <div className="ml-auto flex shrink-0 items-center gap-2">{end}</div>
      )}
    </div>
  )
}
