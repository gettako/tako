import * as React from "react"

import { cn } from "@/lib/utils"

export interface TakoLogoProps extends React.SVGProps<SVGSVGElement> {
  title?: string
}

/**
 * The Tako mark: a hexagon (container) wrapping a node graph, with one
 * node fixed to the emerald telemetry-healthy color used by
 * `telemetry-badge` elsewhere in the design system. See DESIGN.md.
 */
export function TakoLogo({ className, title, ...props }: TakoLogoProps) {
  return (
    <svg
      role="img"
      viewBox="0 0 100 100"
      fill="none"
      className={cn("shrink-0", className)}
      {...props}
    >
      {title ? <title>{title}</title> : null}
      <polygon
        points="50,6 90,28 90,72 50,94 10,72 10,28"
        stroke="#ff552e"
        strokeWidth="6"
        strokeLinejoin="miter"
      />
      <line x1="50" y1="50" x2="50" y2="6" stroke="#ff552e" strokeWidth="5" />
      <line
        x1="50"
        y1="50"
        x2="90"
        y2="72"
        stroke="#ff552e"
        strokeWidth="5"
      />
      <line
        x1="50"
        y1="50"
        x2="10"
        y2="72"
        stroke="#ff552e"
        strokeWidth="5"
      />
      <circle cx="50" cy="6" r="6" fill="#ff552e" />
      <circle cx="90" cy="72" r="6" fill="#10b981" />
      <circle cx="10" cy="72" r="6" fill="#ff552e" />
      <rect x="41" y="41" width="18" height="18" rx="3" fill="#ff552e" />
    </svg>
  )
}
