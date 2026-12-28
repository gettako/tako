"use client"

import * as React from "react"
import { CheckCircleIcon } from "@phosphor-icons/react"

import { SkipRuleDialog } from "@/components/services/skip-rule-dialog"
import { Button } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import { useDismissFuguFinding, useFuguReview } from "@/hooks/use-tako-pro"
import { isAdminRole } from "@/lib/roles"
import type { FuguFinding } from "@/services/tako-pro.service"

const keyOf = (f: FuguFinding) => [f.serviceId, f.path, ...f.rules].join("\n")

/** Rules that seem to match honest visitors, each with what to do about it. */
export function FuguReviewTab() {
  const isAdmin = isAdminRole(usePlatformData().currentUser.role)
  const query = useFuguReview()
  const dismiss = useDismissFuguFinding()
  const [skipping, setSkipping] = React.useState<FuguFinding | null>(null)
  // The server notices a new exclusion a few seconds later.
  const [done, setDone] = React.useState<string[]>([])
  const findings = query.data?.findings.filter((f) => !done.includes(keyOf(f)))

  if (!findings) {
    return query.error ? (
      <LoadError what="the review" query={query} />
    ) : (
      <p className="border border-border bg-card p-5 text-xs text-muted-foreground">
        Loading...
      </p>
    )
  }
  if (findings.length === 0) {
    return (
      <EmptyState
        icon={CheckCircleIcon}
        title="Nothing to review"
        description="No rule matched several ordinary visitors at the same place in the last 14 days."
      />
    )
  }

  return (
    <div className="space-y-4">
      <p className="max-w-prose text-sm text-muted-foreground">
        These rules matched several visitors who did nothing else suspicious.
        They may be false alarms. Look at a path before you skip a rule there.
      </p>

      {dismiss.error && (
        <p role="alert" className="text-xs text-destructive">
          {dismiss.error.message}
        </p>
      )}

      <ul className="tk-enter divide-y divide-border overflow-hidden border border-border bg-card">
        {findings.map((f) => (
          <li
            key={keyOf(f)}
            className="flex flex-col gap-3 px-5 py-4 text-[13px] leading-5 sm:px-6 lg:grid lg:grid-cols-[minmax(0,1fr)_auto_auto] lg:gap-6"
          >
            <div className="wrap-anywhere text-muted-foreground">
              <p className="font-medium text-foreground">
                {f.service}{" "}
                <span
                  className="font-mono font-normal"
                  title={f.examples.join("\n") || undefined}
                >
                  {f.path}
                </span>
              </p>
              <p className="font-mono">{f.rules.join(", ")}</p>
            </div>
            <p className="text-muted-foreground tabular-nums">
              {f.visitors} visitors, {f.requests} requests
              {f.blocked > 0 && (
                <span className="block text-destructive">
                  {f.blocked} blocked
                </span>
              )}
            </p>
            {isAdmin && (
              <div className="flex gap-2 max-sm:flex-col">
                <Button
                  type="button"
                  size="sm"
                  className="max-sm:min-h-11"
                  onClick={() => setSkipping(f)}
                >
                  {f.rules.length > 1 ? "Skip rules" : "Skip rule"}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="max-sm:min-h-11"
                  disabled={dismiss.isPending}
                  onClick={() => dismiss.mutate(f)}
                >
                  Not a false alarm
                </Button>
              </div>
            )}
          </li>
        ))}
      </ul>

      {skipping && (
        <SkipRuleDialog
          serviceId={skipping.serviceId}
          path={skipping.path}
          rules={skipping.rules.map((name) => ({ name, variables: [] }))}
          onSaved={() => setDone([...done, keyOf(skipping)])}
          onClose={() => setSkipping(null)}
        />
      )}
    </div>
  )
}
