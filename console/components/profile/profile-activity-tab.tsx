"use client"

import * as React from "react"
import Link from "next/link"
import {
  Activity,
  ArrowUpRight,
  CheckCircle2,
  Clock,
  ShieldAlert,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { usePlatformData } from "@/context/platform-data-context"
import { useAuditLogs } from "@/hooks/use-audit"

export function ProfileActivityTab() {
  const { currentUser } = usePlatformData()
  const { data: auditLogs = [], isPending, error } = useAuditLogs()

  // The API cannot filter by actor: this only sees the latest entries of everyone.
  const operatorLogs = auditLogs
    .filter((log) => log.actor.id === currentUser.id)
    .slice(0, 10)

  return (
    <div className="space-y-6">
      <div className="tk-enter space-y-4 border border-border bg-card p-5">
        <div className="flex flex-col gap-3 border-b border-border pb-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <div className="flex items-center gap-2">
              <Activity className="size-4 text-primary" />
              <h2 className="text-sm font-semibold text-foreground">
                Your activity
              </h2>
            </div>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Your latest entries in the audit log.
            </p>
          </div>

          <Link href="/audit-logs">
            <Button
              type="button"
              variant="outline"
              size="xs"
              className="gap-1.5 text-xs"
            >
              <span>View All Audit Logs</span>
              <ArrowUpRight className="size-3" />
            </Button>
          </Link>
        </div>

        {/* Activity Stream */}
        {error ? (
          <p role="alert" className="text-xs text-destructive">
            The audit log could not be read: {error.message}
          </p>
        ) : operatorLogs.length === 0 ? (
          <div className="border border-dashed border-border p-8 text-center text-xs text-muted-foreground">
            {isPending
              ? "Loading..."
              : auditLogs.length === 0
                ? "No activity yet."
                : `None of the latest ${auditLogs.length} audit log entries are yours.`}
          </div>
        ) : (
          <div className="space-y-2">
            {operatorLogs.map((log) => (
              <div
                key={log.id}
                className="flex flex-col gap-2 border-t border-border pt-3 transition-colors hover:bg-muted/30 sm:flex-row sm:items-center sm:justify-between"
              >
                <div className="flex items-start gap-3">
                  <div className="mt-0.5">
                    {log.status === "success" ? (
                      <CheckCircle2 className="size-4 text-emerald-500" />
                    ) : (
                      <ShieldAlert className="size-4 text-destructive" />
                    )}
                  </div>
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-xs font-semibold text-foreground">
                        {log.action}
                      </span>
                      <span className="py-0.2 border border-border bg-muted px-1.5 font-mono text-xs text-primary capitalize">
                        {log.category}
                      </span>
                    </div>
                    <p className="text-xs text-muted-foreground">
                      Target:{" "}
                      <strong className="font-mono text-foreground">
                        {log.target}
                      </strong>{" "}
                      — {log.details}
                    </p>
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-1.5 font-mono text-xs text-muted-foreground sm:self-center">
                  <Clock className="size-3" />
                  <span>{log.timestamp}</span>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
