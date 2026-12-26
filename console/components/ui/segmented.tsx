import type * as React from "react"

import { cn } from "@/lib/utils"

/** One choice out of a few, in the look of the tabs and the height of the buttons beside it. */
export function Segmented<T extends string>({
  label,
  options,
  value,
  onChange,
  disabled,
  size = "default",
  className,
}: {
  label: string
  options: {
    id: T
    label: string
    /** On a phone the icon stands alone. */
    icon?: React.ComponentType<{ className?: string }>
  }[]
  value: T
  onChange: (id: T) => void
  disabled?: boolean
  size?: "default" | "sm"
  className?: string
}) {
  return (
    <fieldset
      aria-label={label}
      disabled={disabled}
      className={cn(
        "flex shrink-0 rounded-xl bg-muted p-1 disabled:opacity-60",
        className
      )}
    >
      {options.map(({ id, label: text, icon: Icon }) => (
        <button
          key={id}
          type="button"
          aria-pressed={value === id}
          aria-label={Icon && text}
          title={Icon && text}
          onClick={() => onChange(id)}
          className={cn(
            "flex flex-1 items-center justify-center gap-1.5 whitespace-nowrap",
            size === "sm"
              ? "min-h-7 px-2 text-xs sm:min-h-6"
              : "min-h-9 px-3 text-sm sm:min-h-7",
            value === id
              ? "tk-chip font-medium text-foreground"
              : "text-muted-foreground hover:text-foreground"
          )}
        >
          {Icon && <Icon className="size-3.5" />}
          <span className={cn(Icon && "max-sm:hidden")}>{text}</span>
        </button>
      ))}
    </fieldset>
  )
}
