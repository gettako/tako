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

/** Turns the pages of a list that is newest first. Nothing is shown for a single page. */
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
