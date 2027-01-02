"use client"

import { EyeIcon } from "@phosphor-icons/react"
import * as React from "react"

import { AttackLabel } from "@/components/fugu/attack-label"
import { SkipRuleDialog } from "@/components/services/skip-rule-dialog"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { LoadError } from "@/components/ui/load-error"
import {
  useFuguImpact,
  useFuguStrictTrial,
  useSaveServiceFugu,
} from "@/hooks/use-fugu"
import { failureMessage } from "@/lib/failure"
import {
  attackKinds,
  describeImpact,
  fuguSettings,
  isOwnRule,
  readableUrl,
} from "@/lib/fugu"
import type { FuguImpactPath, ServiceFugu } from "@/services/fugu.service"

const REASONS = {
  too_large: "Text too long for Strict",
  timeout: "Check took too long",
}

/** What the next stricter setting would have refused, and the switch to it. */
export function FuguImpactDialog({
  serviceId,
  saved,
  canEdit,
  onClose,
}: {
  serviceId: string
  saved: ServiceFugu
  canEdit: boolean
  onClose: () => void
}) {
  const query = useFuguImpact(serviceId)
  const trial = useFuguStrictTrial(serviceId)
  const save = useSaveServiceFugu(serviceId)
  const [skipping, setSkipping] = React.useState<FuguImpactPath | null>(null)
  const impact = query.data
  const isStrict = saved.mode === "block"
  const label = isStrict ? "Strict" : "Block"
  const isBusy = trial.isPending || save.isPending
  const hidden = impact ? impact.pathCount - impact.paths.length : 0

  const handleUse = () =>
    save.mutate(
      {
        ...fuguSettings(saved),
        ...(isStrict ? { profile: "strict" } : { mode: "block" }),
      },
      { onSuccess: onClose }
    )

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <EyeIcon className="size-4 shrink-0 text-primary" />
            <span>{label} Preview</span>
          </DialogTitle>
          {impact && (
            <DialogDescription>{describeImpact(impact)}</DialogDescription>
          )}
        </DialogHeader>

        <LoadError what="the preview" query={query} />
        {query.isPending && (
          <p className="text-xs text-muted-foreground">Loading...</p>
        )}
        {trial.error && (
          <p role="alert" className="text-xs wrap-anywhere text-destructive">
            {failureMessage("change the trial", trial.error)}
          </p>
        )}
        {save.error && (
          <p role="alert" className="text-xs wrap-anywhere text-destructive">
            {failureMessage("save the Fugu settings", save.error)}
          </p>
        )}

        {impact && impact.paths.length > 0 && (
          <div className="max-h-96 overflow-y-auto border-y border-border">
            <table className="w-full table-fixed text-left text-[13px]">
              <thead className="sticky top-0 bg-popover tk-label text-muted-foreground">
                <tr>
                  <th className="py-2.5 pr-3">Path</th>
                  <th className="w-22 px-3 py-2.5 text-right">Requests</th>
                  <th className="w-24 px-3 py-2.5 text-right">Addresses</th>
                  {canEdit && (
                    <th className="w-32 py-2.5 pl-3 max-sm:hidden">
                      <span className="sr-only">Actions</span>
                    </th>
                  )}
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {impact.paths.map((row) => (
                  <PathRow
                    key={`${row.reason} ${row.path}`}
                    row={row}
                    canEdit={canEdit}
                    onSkip={() => setSkipping(row)}
                  />
                ))}
              </tbody>
            </table>
            {hidden > 0 && (
              <p className="border-t border-border py-2.5 text-xs text-muted-foreground">
                {hidden.toLocaleString("en")} more{" "}
                {hidden === 1 ? "path" : "paths"} with fewer addresses.
              </p>
            )}
          </div>
        )}

        {canEdit && impact && (
          <DialogFooter>
            {isStrict && (
              <Button
                type="button"
                variant={impact.since ? "outline" : "default"}
                className="max-sm:min-h-11"
                disabled={isBusy}
                onClick={() => trial.mutate(!impact.until)}
              >
                {impact.until
                  ? "Stop Trial"
                  : impact.since
                    ? "Try Again"
                    : "Try Strict"}
              </Button>
            )}
            {(!isStrict || impact.since) && (
              <Button
                type="button"
                className="max-sm:min-h-11"
                disabled={isBusy}
                onClick={handleUse}
              >
                {save.isPending ? "Saving..." : `Use ${label}`}
              </Button>
            )}
          </DialogFooter>
        )}

        {skipping && (
          <SkipRuleDialog
            serviceId={serviceId}
            path={skipping.path}
            rules={skipping.rules.filter((rule) => !isOwnRule(rule.name))}
            onSaved={() => void query.refetch()}
            onClose={() => setSkipping(null)}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function PathRow({
  row,
  canEdit,
  onSkip,
}: {
  row: FuguImpactPath
  canEdit: boolean
  onSkip: () => void
}) {
  const kinds = attackKinds(row.rules)
  const example = readableUrl(row.path + (row.query ? `?${row.query}` : ""))
  const canSkip = canEdit && row.rules.some((rule) => !isOwnRule(rule.name))
  const skip = (className: string) =>
    canSkip && (
      <Button
        type="button"
        variant="outline"
        size="sm"
        className={className}
        aria-label={`Not an Attack: ${row.path}`}
        onClick={onSkip}
      >
        Not an Attack
      </Button>
    )

  return (
    <tr className="align-top">
      <td className="py-2.5 pr-3">
        <p
          className="font-mono wrap-anywhere text-foreground sm:truncate"
          title={`${row.method} ${example}`}
        >
          {row.method} {example}
        </p>
        <p className="text-xs wrap-anywhere text-muted-foreground">
          {row.reason === "rules"
            ? kinds.map((kind, index) => (
                <React.Fragment key={kind}>
                  {index > 0 && ", "}
                  <AttackLabel label={kind} />
                </React.Fragment>
              ))
            : REASONS[row.reason]}
        </p>
        {skip("mt-2 min-h-11 sm:hidden")}
      </td>
      <td className="px-3 py-2.5 text-right text-foreground tabular-nums">
        {row.requests.toLocaleString("en")}
      </td>
      <td className="px-3 py-2.5 text-right text-foreground tabular-nums">
        {row.addresses.toLocaleString("en")}
      </td>
      {canEdit && (
        <td className="py-2.5 pl-3 text-right max-sm:hidden">{skip("")}</td>
      )}
    </tr>
  )
}
