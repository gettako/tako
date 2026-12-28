"use client"

import { SearchableSelect } from "@/components/ui/searchable-select"
import { useFugu, useSetFuguEventDays } from "@/hooks/use-fugu"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import { retentionOptions } from "@/lib/fugu"

/** How long caught requests are kept. Only for an admin. */
export function FuguRetention() {
  const { data } = useFugu()
  const save = useSetFuguEventDays()
  if (!data) return null

  const handleChange = async (value: string) => {
    const days = Number(value)
    if (days === data.eventDays) return
    const confirmed =
      days > data.eventDays ||
      (await confirmAction({
        title: "Keep caught requests for a shorter time?",
        description: `Requests older than ${days === 1 ? "1 day" : `${days} days`} are deleted now, from all services. This cannot be undone.`,
        label: "Delete older requests",
        destructive: true,
      }))
    if (confirmed) save.mutate(days)
  }

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-end gap-3 text-xs text-muted-foreground">
        <span aria-hidden="true">Keep requests for</span>
        <SearchableSelect
          aria-label="Keep requests for"
          value={String(data.eventDays)}
          onChange={(value) => void handleChange(value)}
          options={retentionOptions(data.eventDays)}
          disabled={save.isPending}
          className="w-28"
        />
      </div>
      {save.error && (
        <p role="alert" className="text-right text-xs text-destructive">
          {failureMessage("save it", save.error)}
        </p>
      )}
    </div>
  )
}
