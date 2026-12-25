import * as React from "react"

import { cn } from "@/lib/utils"

export interface TakoLogoProps extends React.SVGProps<SVGSVGElement> {
  title?: string
}

/** Slate on light surfaces, light on dark ones; the frame carries .dark. */
export const TAKO_INK = "text-[#1d293d] dark:text-[#f1f5f9]"

export const TAKO_SQUARE =
  "M7.5 12h9a3.5 3.5 0 0 1 3.5 3.5v9a3.5 3.5 0 0 1-3.5 3.5h-9a3.5 3.5 0 0 1-3.5-3.5v-9a3.5 3.5 0 0 1 3.5-3.5z"
export const TAKO_ARM = "M26 26V12a6 6 0 0 0-6-6H10a4 4 0 0 0-4 4"

/**
 * The Tako mark: an orange arm that takes hold of a server you own. Drawn on
 * a 32 unit grid with even edges so it stays sharp at 16px; the viewBox is
 * cropped to the visible mark.
 */
export function TakoLogo({ className, title, ...props }: TakoLogoProps) {
  return (
    <svg
      role="img"
      aria-hidden={title ? undefined : true}
      viewBox="4 4 24 24"
      fill="none"
      className={cn("shrink-0", TAKO_INK, className)}
      {...props}
    >
      {title ? <title>{title}</title> : null}
      <path d={TAKO_SQUARE} fill="currentColor" />
      <path
        d={TAKO_ARM}
        stroke="#ff552e"
        strokeWidth={4}
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  )
}
