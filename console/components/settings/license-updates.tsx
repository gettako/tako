"use client"

import * as React from "react"
import { ArrowsClockwiseIcon } from "@phosphor-icons/react"

import { LicenseListDialog } from "@/components/settings/tako-pro-license-dialog"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  usePasteLicenseList,
  useSaveTakoProSettings,
  type useCheckTakoPro,
} from "@/hooks/use-tako-pro"
import { formatRelativeTime } from "@/lib/adapters"
import { prettyJson } from "@/lib/tako-pro"
import type { TakoProStatus } from "@/services/tako-pro.service"

const ONLINE = [
  {
    id: "check-in",
    short: "Once a day",
    label: "Automatic, once a day",
    hint: "Sends the nodes in use and the versions. Renewals arrive by themselves.",
  },
  {
    id: "file",
    short: "Only revoked licenses, once a week",
    label: "Only revoked licenses, once a week",
    hint: "Sends no license and no ID. You paste renewals.",
  },
  {
    id: "off",
    short: "Never, this server works offline",
    label: "Never, this server works offline",
    hint: "You paste renewals and the list yourself.",
  },
] as const

const BUTTON = "max-sm:min-h-11"

/** How the license is kept up to date, in one line with a dialog behind it. */
export function LicenseUpdates({
  status,
  check,
  hasRefresh = false,
}: {
  status: TakoProStatus
  check: ReturnType<typeof useCheckTakoPro>
  /** The button that checks in is already beside the license. */
  hasRefresh?: boolean
}) {
  const [isOpen, setOpen] = React.useState(false)
  const error = check.error?.message ?? status.checkError
  const choice = ONLINE.find(({ id }) => id === status.online)?.short
  const contact = status.checkedAt
    ? `last contact ${formatRelativeTime(status.checkedAt).toLowerCase()}`
    : "no contact so far"

  return (
    <div className="space-y-2 px-5 py-4 sm:px-6">
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <div className="space-y-1 text-sm">
          <h3 className="text-xs font-medium text-foreground">
            License Updates
          </h3>
          <p className="text-foreground">
            {status.online === "off" ? choice : `${choice}, ${contact}`}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {status.online !== "off" &&
            !(hasRefresh && status.online === "check-in") && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className={BUTTON}
                disabled={check.isPending}
                onClick={() => check.mutate()}
              >
                <ArrowsClockwiseIcon />
                {check.isPending ? "Checking..." : "Check Now"}
              </Button>
            )}
          <Button
            type="button"
            size="sm"
            variant="outline"
            className={BUTTON}
            aria-label="Change license updates"
            onClick={() => setOpen(true)}
          >
            Change
          </Button>
        </div>
      </div>
      {error && !check.isPending && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {error} Tako Pro keeps working.
        </p>
      )}
      {isOpen && (
        <LicenseUpdatesDialog status={status} onClose={() => setOpen(false)} />
      )}
    </div>
  )
}

function LicenseUpdatesDialog({
  status,
  onClose,
}: {
  status: TakoProStatus
  onClose: () => void
}) {
  const save = useSaveTakoProSettings()
  const list = usePasteLicenseList()
  const [online, setOnline] = React.useState(status.online)
  const [pasting, setPasting] = React.useState(false)
  const id = React.useId()

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <form
          className="contents"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate({ online }, { onSuccess: onClose })
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ArrowsClockwiseIcon className="size-4 shrink-0" />
              License Updates
            </DialogTitle>
            <DialogDescription>
              How this server hears about renewals and revoked licenses.
            </DialogDescription>
          </DialogHeader>

          <fieldset className="space-y-4">
            <legend className="sr-only">License updates</legend>
            {ONLINE.map((choice) => (
              <label
                key={choice.id}
                className="flex cursor-pointer items-start gap-2.5 text-sm text-foreground max-sm:min-h-11"
              >
                <Checkbox
                  type="radio"
                  name={`${id}-online`}
                  className="mt-0.5"
                  checked={online === choice.id}
                  onChange={() => setOnline(choice.id)}
                />
                <span className="space-y-1">
                  <span className="block">{choice.label}</span>
                  <span className="block text-xs text-muted-foreground">
                    {choice.hint}
                  </span>
                </span>
              </label>
            ))}
            {online === "off" && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className={`${BUTTON} ml-6.5`}
                onClick={() => {
                  if (!list.isPending) list.reset()
                  setPasting(true)
                }}
              >
                Paste a List
              </Button>
            )}
          </fieldset>

          {status.lastSent && (
            <details className="text-xs text-muted-foreground">
              <summary className="cursor-pointer text-foreground max-sm:py-3">
                What Was Sent Last
              </summary>
              <pre className="mt-2 overflow-x-auto border border-border bg-muted/40 p-3 font-mono">
                {prettyJson(status.lastSent)}
              </pre>
            </details>
          )}
          {save.error && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {save.error.message}
            </p>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              className={BUTTON}
              onClick={onClose}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              className={BUTTON}
              disabled={online === status.online || save.isPending}
            >
              {save.isPending ? "Saving..." : "Save"}
            </Button>
          </DialogFooter>
        </form>
        {/* Outside the form: its submit would also submit this one. */}
        {pasting && (
          <LicenseListDialog list={list} onClose={() => setPasting(false)} />
        )}
      </DialogContent>
    </Dialog>
  )
}
