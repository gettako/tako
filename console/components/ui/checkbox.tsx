import * as React from "react"
import { CheckIcon } from "@phosphor-icons/react"

import { cn } from "@/lib/utils"

/** A native checkbox or radio button drawn in the colors of the theme. */
export function Checkbox({
  className,
  type = "checkbox",
  ...props
}: Omit<React.ComponentProps<"input">, "type"> & {
  type?: "checkbox" | "radio"
}) {
  return (
    <span className={cn("relative inline-flex size-4 shrink-0", className)}>
      <input
        type={type}
        className={cn(
          "peer size-full cursor-pointer appearance-none border border-muted-foreground bg-background transition-colors outline-none checked:border-primary checked:bg-primary focus-visible:border-ring focus-visible:ring-1 focus-visible:ring-ring checked:focus-visible:border-foreground disabled:cursor-not-allowed disabled:opacity-50",
          type === "radio" ? "rounded-full" : "rounded-sm"
        )}
        {...props}
      />
      {type === "radio" ? (
        <span className="pointer-events-none absolute inset-[5px] hidden rounded-full bg-primary-foreground peer-checked:block" />
      ) : (
        <CheckIcon
          weight="bold"
          className="pointer-events-none absolute inset-0.5 hidden size-3 text-primary-foreground peer-checked:block"
        />
      )}
    </span>
  )
}
