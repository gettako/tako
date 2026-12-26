"use client"

import * as React from "react"
import { GridFourIcon, NetworkIcon, TableIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import type { ViewMode } from "@/context/platform-data-context"
import { cn } from "@/lib/utils"

const MODES = {
  grid: { label: "Grid", icon: GridFourIcon },
  table: { label: "Table", icon: TableIcon },
  topology: { label: "Topology", icon: NetworkIcon },
} as const

interface ViewModeToggleProps {
  mode: ViewMode
  modes?: ViewMode[]
  onModeChange: (mode: ViewMode) => void
  className?: string
}

export function ViewModeToggle({
  mode,
  modes = ["grid", "table"],
  onModeChange,
  className,
}: ViewModeToggleProps) {
  return (
    <div
      role="group"
      aria-label="View mode toggle"
      className={cn(
        "inline-flex items-center rounded-lg bg-muted p-[3px]",
        className
      )}
    >
      {modes.map((option) => {
        const { label, icon: Icon } = MODES[option]
        const active = mode === option
        return (
          <Button
            key={option}
            type="button"
            size="xs"
            variant="ghost"
            onClick={() => onModeChange(option)}
            className={cn(
              "h-[30px] gap-1.5 px-2.5 text-xs font-medium transition-colors",
              active
                ? "tk-chip text-foreground hover:bg-[var(--tk-chip)] dark:hover:bg-[var(--tk-chip)]"
                : "text-muted-foreground hover:text-foreground"
            )}
            aria-pressed={active}
          >
            <Icon className="size-3.5" aria-hidden="true" />
            <span>{label}</span>
          </Button>
        )
      })}
    </div>
  )
}
