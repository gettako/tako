"use client"

import * as React from "react"
import { motion } from "motion/react"

import { useScrollActiveTab } from "@/hooks/use-scroll-active-tab"
import { cn } from "@/lib/utils"

/** The sections of a page: a tray with the active section as a raised pill. */
export function TabBar<T extends string>({
  label,
  tabs,
  value,
  onChange,
}: {
  label: string
  tabs: { id: T; label: string; extra?: React.ReactNode }[]
  value: T
  onChange: (value: T) => void
}) {
  const ref = useScrollActiveTab<HTMLElement>(value)
  const layoutId = React.useId()

  return (
    <nav
      ref={ref}
      aria-label={label}
      className="flex w-fit max-w-full [scrollbar-width:none] overflow-x-auto rounded-xl bg-muted p-1 [&::-webkit-scrollbar]:hidden"
    >
      {tabs.map((tab) => {
        const active = tab.id === value
        return (
          <button
            key={tab.id}
            type="button"
            aria-current={active ? "true" : undefined}
            onClick={() => onChange(tab.id)}
            className={cn(
              "relative flex min-h-11 shrink-0 items-center gap-2 rounded-lg px-3 text-sm whitespace-nowrap transition-colors focus-visible:-outline-offset-2 sm:min-h-8",
              active
                ? "font-semibold text-primary-foreground"
                : "text-muted-foreground hover:text-foreground"
            )}
          >
            {active && (
              <motion.span
                layoutId={layoutId}
                className="absolute inset-0 tk-hold"
                transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
              />
            )}
            <span className="relative">{tab.label}</span>
            {tab.extra && (
              <span
                className={cn("relative flex", active && "text-foreground")}
              >
                {tab.extra}
              </span>
            )}
          </button>
        )
      })}
    </nav>
  )
}
