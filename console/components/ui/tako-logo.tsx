import * as React from "react"

import { cn } from "@/lib/utils"

export interface TakoLogoProps extends React.SVGProps<SVGSVGElement> {
  title?: string
}

/** Maroon on light surfaces, cream on dark ones; the frame carries .dark. */
export const TAKO_INK = "text-[#4a2420] dark:text-[#f4e7e1]"
/** Rust on light surfaces, a lighter rust on dark ones. */
export const TAKO_ARMS_INK = "text-[#c25a3c] dark:text-[#e8805f]"

export const TAKO_ARCH = "M8 22V12a8 8 0 0 1 16 0v10"
export const TAKO_ARMS = "M12 16v8a4 4 0 0 1-8 0M20 16v8a4 4 0 0 0 8 0"

/** The mark's three strokes; the arms first, so the arch's legs sit over them. */
export function TakoMarkPaths() {
  return (
    <g strokeWidth={3.5} strokeLinecap="round" strokeLinejoin="round">
      <path d={TAKO_ARMS} stroke="currentColor" className={TAKO_ARMS_INK} />
      <path d={TAKO_ARCH} stroke="currentColor" />
    </g>
  )
}

/**
 * The Tako mark, Branch: a master arch with two worker arms hooked into it.
 * Drawn on a 32 unit grid; the viewBox is cropped to the visible mark.
 */
export function TakoLogo({ className, title, ...props }: TakoLogoProps) {
  return (
    <svg
      role="img"
      aria-hidden={title ? undefined : true}
      viewBox="2.25 2.25 27.5 27.5"
      fill="none"
      className={cn("shrink-0", TAKO_INK, className)}
      {...props}
    >
      {title ? <title>{title}</title> : null}
      <TakoMarkPaths />
    </svg>
  )
}
