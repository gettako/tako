import type * as React from "react"
import { CaretRightIcon } from "@phosphor-icons/react"

import { cn } from "@/lib/utils"

/** One choice out of a few, in the look of the tabs. */
export function Segmented<T extends string>({
  label,
  options,
  value,
  onChange,
  disabled,
}: {
  label: string
  options: { id: T; label: string }[]
  value: T
  onChange: (id: T) => void
  disabled?: boolean
}) {
  return (
    <fieldset
      aria-label={label}
      disabled={disabled}
      className="flex rounded-xl bg-[var(--tk-strip)] p-1 disabled:opacity-60 dark:bg-background"
    >
      {options.map((option) => (
        <button
          key={option.id}
          type="button"
          aria-pressed={value === option.id}
          onClick={() => onChange(option.id)}
          className={cn(
            "min-h-11 flex-1 rounded-lg border px-3 text-sm sm:min-h-8",
            value === option.id
              ? "border-input bg-card font-medium text-foreground dark:bg-muted"
              : "border-transparent text-muted-foreground hover:text-foreground"
          )}
        >
          {option.label}
        </button>
      ))}
    </fieldset>
  )
}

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
