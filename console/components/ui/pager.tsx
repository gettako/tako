import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

export interface Pages {
  page: number
  /** Not set on the last page. */
  onOlder?: () => void
  /** Not set on the first page. */
  onNewer?: () => void
  isLoading?: boolean
}

/**
 * Turns the pages of a table that is newest first. Nothing is shown for a single page. A timeline, or
 * a list that belongs to what is shown above it, grows with ShowOlder instead.
 */
export function Pager({
  page,
  onOlder,
  onNewer,
  isLoading,
  className,
}: Pages & { className?: string }) {
  if (!onOlder && !onNewer) return null
  return (
    <nav
      aria-label="Pages"
      className={cn(
        "flex items-center justify-end gap-2 text-xs text-muted-foreground tabular-nums",
        className
      )}
    >
      <span className="mr-2">Page {page.toLocaleString()}</span>
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="max-sm:min-h-11"
        disabled={!onNewer || isLoading}
        onClick={onNewer}
      >
        Newer
      </Button>
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="max-sm:min-h-11"
        disabled={!onOlder || isLoading}
        onClick={onOlder}
      >
        Older
      </Button>
    </nav>
  )
}

/** Adds older entries below the ones that are there. */
export function ShowOlder({
  isLoading,
  onClick,
}: {
  isLoading: boolean
  onClick: () => void
}) {
  return (
    <div className="flex justify-center border-t border-border p-2">
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="max-sm:min-h-11"
        disabled={isLoading}
        onClick={onClick}
      >
        {isLoading ? "Loading..." : "Show older"}
      </Button>
    </div>
  )
}
