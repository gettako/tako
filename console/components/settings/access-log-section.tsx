"use client"

import * as React from "react"
import { ListBulletsIcon } from "@phosphor-icons/react"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { usePlatformData } from "@/context/platform-data-context"
import { useSetTraefikAccessLog, useTraefikAccessLog } from "@/hooks/use-domain"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import type { TraefikAccessLogNode } from "@/services/domain.service"
import { USER_ROLE } from "@/types/platform"

const RESULT_LABEL: Record<TraefikAccessLogNode["result"], string> = {
  changed: "Restarted",
  unchanged: "Already set",
  offline: "Offline",
  failed: "Failed",
}

/** Turns the Traefik access log of every node on or off (#393). */
export function AccessLogSection() {
  const { currentUser } = usePlatformData()
  const canEdit =
    currentUser?.role === USER_ROLE.ADMIN ||
    currentUser?.role === USER_ROLE.OWNER
  const accessLog = useTraefikAccessLog()
  const setAccessLog = useSetTraefikAccessLog()
  const [nodes, setNodes] = React.useState<TraefikAccessLogNode[] | null>(null)
  const [error, setError] = React.useState<string | null>(null)

  const enabled = accessLog.data?.enabled
  const change = async () => {
    if (enabled === undefined) return
    const next = !enabled
    const ok = await confirmAction({
      title: next
        ? "Turn the access log on?"
        : "Turn the access log off on every node?",
      description: next
        ? "Traefik restarts on every node, one after the other, and its sites are unreachable for a few seconds."
        : "The Live page and the access logs of services stop showing traffic. Traefik restarts on every node, one after the other, and its sites are unreachable for a few seconds. An access log set up by hand in traefik.yml is removed.",
      label: next ? "Turn on and restart" : "Turn off and restart",
      destructive: !next,
    })
    if (!ok) return
    setError(null)
    setNodes(null)
    try {
      const answer = await setAccessLog.mutateAsync(next)
      setNodes(answer.nodes ?? [])
    } catch (e) {
      setError(failureMessage("change the access log", e))
    }
  }

  return (
    <div
      id="access-log"
      className="tk-enter space-y-4 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        icon={ListBulletsIcon}
        title="Traefik access log"
        description={
          enabled === false
            ? "Off on every node. The Live page shows no traffic."
            : "On every node. The Live page and the access logs of services come from it."
        }
        action={
          canEdit && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void change()}
              disabled={enabled === undefined || setAccessLog.isPending}
            >
              {setAccessLog.isPending
                ? "Restarting Traefik..."
                : enabled === false
                  ? "Turn on"
                  : "Turn off"}
            </Button>
          )
        }
      />
      {accessLog.error && (
        <p role="alert" className="text-xs text-destructive">
          {failureMessage("read the access log setting", accessLog.error)}
        </p>
      )}
      {error && (
        <p role="alert" className="text-xs text-destructive">
          {error}
        </p>
      )}
      {nodes && nodes.length > 0 && (
        <ul className="space-y-1 font-mono text-xs" aria-label="Nodes">
          {nodes.map((n) => (
            <li key={n.id} className="flex flex-wrap gap-x-3">
              <span className="text-foreground">{n.name}</span>
              <span
                className={
                  n.result === "failed"
                    ? "text-destructive"
                    : n.result === "offline"
                      ? "text-amber-500"
                      : "text-muted-foreground"
                }
              >
                {RESULT_LABEL[n.result]}
                {n.error ? `: ${n.error}` : ""}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
