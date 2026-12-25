import { cn } from "@/lib/utils"
import { TAKO_ARM, TAKO_INK, TAKO_SQUARE } from "@/components/ui/tako-logo"

// "Tako" in Inter Medium, converted to paths so it does not depend on a font.
const WORDMARK =
  "M1.01 -14.53H6.23V0H8.8V-14.53H14V-16.73H1.01Z M18.05 0.28C20.08 0.28 21.27 -0.74 21.75 -1.72H21.88V0H24.27V-8.33C24.27 -11.96 21.38 -12.71 19.36 -12.71C17.13 -12.71 15.02 -11.84 14.16 -9.59L16.49 -8.98C16.83 -9.84 17.76 -10.7 19.4 -10.7C20.97 -10.7 21.8 -9.89 21.8 -8.5V-8.43C21.8 -7.55 20.84 -7.56 18.63 -7.3C16.26 -7.03 13.8 -6.4 13.8 -3.55C13.8 -1.08 15.66 0.28 18.05 0.28ZM18.6 -1.71C17.22 -1.71 16.23 -2.32 16.23 -3.52C16.23 -4.81 17.37 -5.28 18.77 -5.47C19.53 -5.57 21.44 -5.77 21.81 -6.13V-4.53C21.81 -3.05 20.61 -1.71 18.6 -1.71Z M27.13 0H29.6V-4.42L30.81 -5.63L35.04 0H38.09L32.69 -7.14L37.75 -12.56H34.78L29.83 -7.25H29.6V-16.73H27.13Z M44.29 0.26C47.83 0.26 50.17 -2.34 50.17 -6.21C50.17 -10.12 47.83 -12.71 44.29 -12.71C40.76 -12.71 38.43 -10.12 38.43 -6.21C38.43 -2.34 40.76 0.26 44.29 0.26ZM44.29 -1.83C42.03 -1.83 40.95 -3.83 40.95 -6.21C40.95 -8.62 42.03 -10.62 44.29 -10.62C46.59 -10.62 47.66 -8.61 47.66 -6.21C47.66 -3.83 46.59 -1.83 44.29 -1.83Z"

const VIEW_WIDTH = 86.16

/**
 * The official Tako lockup: the mark with the wordmark on its right, the same
 * artwork as docs/logo in the README. `height` is the height of the mark.
 */
export function TakoLockup({
  className,
  height = 28,
}: {
  className?: string
  height?: number
}) {
  return (
    <svg
      role="img"
      aria-label="Tako"
      viewBox={`4 4 ${VIEW_WIDTH} 24`}
      height={height}
      width={Math.round((height * VIEW_WIDTH) / 24)}
      fill="none"
      className={cn("shrink-0", TAKO_INK, className)}
    >
      <path d={TAKO_SQUARE} fill="currentColor" />
      <path
        d={TAKO_ARM}
        stroke="#ff552e"
        strokeWidth={4}
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path
        transform="translate(39.99 24.37)"
        d={WORDMARK}
        fill="currentColor"
      />
    </svg>
  )
}
