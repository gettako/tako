"use client"

import * as React from "react"
import Link from "next/link"
import { ArrowUpRightIcon, PulseIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Timeline, TimelineItem } from "@/components/ui/timeline"
import { usePlatformData } from "@/context/platform-data-context"
import { formatDateTime } from "@/lib/adapters"
import { useAuditLogPage } from "@/hooks/use-audit"
import { usePageNumber } from "@/hooks/use-pages"
import { Pager } from "@/components/ui/pager"

export function ProfileActivityTab() {
  const { currentUser } = usePlatformData()
  const [page, setPage] = usePageNumber()
  const { data, isPending, isPlaceholderData, error } = useAuditLogPage(
    { actorId: currentUser.id },
    page
  )
  const logs = data?.items ?? []

  return (
    <div className="space-y-6">
      <div className="tk-enter space-y-4 border border-border bg-card p-5">
        <div className="flex flex-col gap-3 border-b border-border pb-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <div className="flex items-center gap-2">
              <PulseIcon className="size-4 text-primary" />
              <h2 className="text-sm font-semibold text-foreground">
                Your activity
              </h2>
            </div>
          </div>

          <Link href="/audit-logs">
            <Button type="button" variant="outline" size="sm">
              <span>View All Audit Logs</span>
              <ArrowUpRightIcon />
            </Button>
          </Link>
        </div>

        {/* Activity Stream */}
        {error ? (
          <p role="alert" className="text-xs text-destructive">
            The audit log could not be read: {error.message}
          </p>
        ) : logs.length === 0 ? (
          <div className="p-8 text-center text-xs text-muted-foreground">
            {isPending ? "Loading..." : "No activity yet."}
          </div>
        ) : (
          <Timeline>
            {logs.map((log) => (
              <TimelineItem
                key={log.id}
                dotClass={
                  log.status === "success" ? "bg-emerald-500" : "bg-destructive"
                }
                title={
                  <>
                    {log.action}
                    {log.status !== "success" && (
                      <span className="sr-only">, {log.status}</span>
                    )}
                  </>
                }
                time={formatDateTime(log.timestamp)}
              >
                <span className="text-foreground">{log.target}</span>{" "}
                {log.details}
              </TimelineItem>
            ))}
          </Timeline>
        )}
        <Pager
          page={page}
          isLoading={isPlaceholderData}
          onNewer={page > 1 ? () => setPage(page - 1) : undefined}
          onOlder={data?.hasOlder ? () => setPage(page + 1) : undefined}
        />
      </div>
    </div>
  )
}
