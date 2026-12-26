import type * as React from "react"
import { CaretRightIcon } from "@phosphor-icons/react"

/** Something most people skip: one line that opens. */
export function Disclosure({
  title,
  value,
  children,
}: {
  title: string
  value?: string
  children: React.ReactNode
}) {
  return (
    <details className="group border-t border-border">
      <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 text-sm text-foreground [&::-webkit-details-marker]:hidden">
        <CaretRightIcon
          aria-hidden="true"
          className="size-3.5 shrink-0 text-muted-foreground transition-transform group-open:rotate-90"
        />
        {title}
        {value && (
          <span className="ml-auto truncate text-xs text-muted-foreground">
            {value}
          </span>
        )}
      </summary>
      <div className="space-y-4 pb-4">{children}</div>
    </details>
  )
}
