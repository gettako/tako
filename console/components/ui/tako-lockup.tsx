import { cn } from "@/lib/utils"

/**
 * The official Tako lockup (mark plus wordmark), the same artwork as
 * docs/logo in the README, followed by its name in katakana. Two files swap with the theme.
 */
export function TakoLockup({
  className,
  height = 28,
}: {
  className?: string
  height?: number
}) {
  const width = Math.round((height * 1137) / 390)
  return (
    <span className={cn("inline-flex shrink-0 items-center gap-2", className)}>
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img
        src="/images/tako-lockup-light.png"
        alt="Tako"
        width={width}
        height={height}
        className="shrink-0 dark:hidden"
      />
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img
        src="/images/tako-lockup-dark.png"
        alt=""
        aria-hidden="true"
        width={width}
        height={height}
        className="hidden shrink-0 dark:block"
      />
      {/* タコ, drawn because the console fonts have no Japanese letters. */}
      <svg
        viewBox="0 0 48 24"
        height={Math.round(height * 0.5)}
        fill="none"
        stroke="currentColor"
        strokeWidth={2.25}
        aria-hidden="true"
        className="shrink-0 text-muted-foreground"
      >
        <path d="M10 2.5C8.5 6.5 6 9.5 2.5 12M8.5 6H20C18.5 13.5 14 19 6 22M8 11.5L16 16.5" />
        <path d="M28 5.5H44.5V21M27 19.5H44.5" />
      </svg>
    </span>
  )
}
