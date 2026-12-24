import * as React from "react"

import { cn } from "@/lib/utils"

export function Timeline({ className, ...props }: React.ComponentProps<"ol">) {
  return <ol className={className} {...props} />
}

/** A dot in a status color with a halo of the same color. Say the status in text as well. */
export function StatusDot({ dotClass }: { dotClass: string }) {
  return (
    <span
      aria-hidden="true"
      className="relative flex size-[18px] shrink-0 items-center justify-center"
    >
      <span
        className={cn("absolute inset-0 rounded-full opacity-20", dotClass)}
      />
      <span className={cn("relative size-2.5 rounded-full", dotClass)} />
    </span>
  )
}

/** One event: a dot with a halo, and a line down to the next event. */
export function TimelineItem({
  dotClass,
  title,
  time,
  children,
}: {
  /** The background color of the dot, such as `bg-emerald-500`. */
  dotClass: string
  title: React.ReactNode
  time: string
  children?: React.ReactNode
}) {
  return (
    <li className="group/item flex gap-3">
      <span
        aria-hidden="true"
        className="mt-px flex shrink-0 flex-col items-center"
      >
        <StatusDot dotClass={dotClass} />
        <span className="my-1 w-px flex-1 bg-border group-last/item:hidden" />
      </span>
      <div className="min-w-0 flex-1 pb-4 text-xs text-muted-foreground">
        <p className="text-sm font-medium break-words text-foreground">
          {title}
        </p>
        {children && <p className="mt-0.5 break-words">{children}</p>}
        <p className="mt-0.5 tabular-nums">{time}</p>
      </div>
    </li>
  )
}
