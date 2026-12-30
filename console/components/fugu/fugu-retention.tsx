"use client"

import { Field, FieldLabel } from "@/components/ui/field"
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
        label: "Delete Older Requests",
        destructive: true,
      }))
    if (confirmed) save.mutate(days)
  }

  return (
    <Field>
      <FieldLabel htmlFor="fugu-retention" className="text-xs">
        Keep requests for
      </FieldLabel>
      <SearchableSelect
        id="fugu-retention"
        value={String(data.eventDays)}
        onChange={(value) => void handleChange(value)}
        options={retentionOptions(data.eventDays)}
        disabled={save.isPending}
      />
      {save.error && (
        <p role="alert" className="text-xs text-destructive">
          {failureMessage("save it", save.error)}
        </p>
      )}
    </Field>
  )
}
