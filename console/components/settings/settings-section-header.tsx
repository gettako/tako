"use client"

import * as React from "react"
import { type Icon } from "@phosphor-icons/react"
import { cn } from "@/lib/utils"

export interface SettingsSectionHeaderProps {
  icon?: Icon
  title: string
  description?: string
  badge?: React.ReactNode
  action?: React.ReactNode
  className?: string
}

/** The head of a panel, over a line to both edges. A table right below it brings the line itself. */
export function SettingsSectionHeader({
  icon: _icon,
  title,
  description,
  badge,
  action,
  className,
}: SettingsSectionHeaderProps) {
  return (
    <div
      data-slot="section-header"
      className={cn(
        "-mx-5 flex flex-col gap-3 border-b border-border px-5 pb-4 last:border-b-0 last:pb-0 has-[+[data-slot=panel-table]]:border-b-0 has-[+[data-slot=panel-table]]:pb-0 sm:-mx-6 sm:flex-row sm:items-center sm:justify-between sm:px-6",
        className
      )}
    >
      <div className="flex items-start gap-3">
        <div className="space-y-0.5">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-sm font-semibold text-foreground">{title}</h2>
            {badge}
          </div>
          {description && (
            <p className="text-xs leading-relaxed text-muted-foreground">
              {description}
            </p>
          )}
        </div>
      </div>

      {action && (
        <div className="flex shrink-0 items-center gap-2 sm:self-center">
          {action}
        </div>
      )}
    </div>
  )
}
