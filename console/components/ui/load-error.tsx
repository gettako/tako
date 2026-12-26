import { Button } from "@/components/ui/button"
import { failureMessage } from "@/lib/failure"

interface LoadErrorProps {
  what: string
  query: { error: Error | null; isFetching: boolean; refetch: () => unknown }
}

export function LoadError({ what, query }: LoadErrorProps) {
  if (!query.error) return null
  return (
    <div
      role="alert"
      className="flex flex-wrap items-center justify-between gap-2 border border-destructive/30 bg-destructive/10 p-3 text-xs text-destructive"
    >
      <span className="min-w-0 break-words">
        {failureMessage(`load ${what}`, query.error)}
      </span>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={query.isFetching}
        onClick={() => void query.refetch()}
      >
        Retry
      </Button>
    </div>
  )
}
