import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

/** How many there are, beside a title. In a box, so that it does not read as part of the title. */
export function CountBadge({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return (
    <span
      className={cn(
        "inline-block border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-normal text-muted-foreground tabular-nums",
        className
      )}
    >
      {children}
    </span>
  )
}
