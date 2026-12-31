"use client"

import { Button } from "@/components/ui/button"
import { confirmAction } from "@/lib/confirm"
import type { AddonUpdate as Update } from "@/services/fugu.service"

/** The same mark as beside the version of Tako. */
export function UpdateAvailable() {
  return (
    <span className="inline-flex items-center gap-1.5 text-primary">
      <span aria-hidden="true" className="size-1.5 bg-primary" />
      Update available
    </span>
  )
}

/** The build of Fugu or Tako Pro that runs, and the button for a newer one. */
export function AddonUpdate({
  name,
  update,
  change,
  interrupts,
  canUpdate,
}: {
  name: "Fugu" | "Tako Pro"
  update: Update
  change: { mutate: () => void; isPending: boolean; error: Error | null }
  /** What does not work while it starts again. */
  interrupts: string
  canUpdate: boolean
}) {
  const updating = change.isPending || update.updating
  const error = change.error?.message ?? update.error
  if (!update.build && !update.available && !updating && !error) return null

  const handleUpdate = async () => {
    const confirmed = await confirmAction({
      title: `Update ${name}?`,
      description: `Downloads the newest build and starts it. ${interrupts} Settings and data stay.`,
      label: `Update ${name}`,
    })
    if (confirmed) change.mutate()
  }

  return (
    <div className="space-y-2 text-xs">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        {update.build && (
          <span className="text-muted-foreground">
            Build{" "}
            <span className="font-mono" title={update.build}>
              {update.build.slice(0, 7)}
            </span>
          </span>
        )}
        {updating ? (
          <output className="text-foreground">Updating...</output>
        ) : (
          update.available && (
            <>
              <UpdateAvailable />
              {canUpdate && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="max-sm:min-h-11"
                  onClick={() => void handleUpdate()}
                >
                  Update {name}
                </Button>
              )}
            </>
          )
        )}
      </div>
      {error && !updating && (
        <p role="alert" className="wrap-anywhere text-destructive">
          {error}
        </p>
      )}
    </div>
  )
}
