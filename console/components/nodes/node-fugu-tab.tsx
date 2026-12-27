"use client"

import * as React from "react"
import { CircleNotchIcon } from "@phosphor-icons/react"

import { UninstallFuguDialog } from "@/components/nodes/uninstall-fugu-dialog"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import { useChangeNodeFugu, useNodeFugu } from "@/hooks/use-fugu"
import { formatRelativeTime } from "@/lib/adapters"
import { confirmAction } from "@/lib/confirm"
import { formatMemory, memoryWarning } from "@/lib/fugu"
import { blocksNewDomains } from "@/lib/ingress"
import { isAdminRole } from "@/lib/roles"
import { cn } from "@/lib/utils"
import type { FuguNode } from "@/services/fugu.service"
import type { ClusterNode } from "@/types/platform"

export function NodeFuguTab({ node }: { node: ClusterNode }) {
  const { currentUser } = usePlatformData()
  const query = useNodeFugu(node.id)
  const change = useChangeNodeFugu(node.id)
  const [uninstalling, setUninstalling] = React.useState(false)
  const fugu = query.data

  if (query.error && !fugu) {
    return <LoadError what="Fugu" query={query} />
  }

  // Why a change is not possible now.
  const obstacle = !node.agentConnected
    ? "This node is offline."
    : !fugu?.installed && blocksNewDomains(node)
      ? "This node has no Traefik, so it receives no requests that Fugu could check."
      : ""

  const handleInstall = async () => {
    const confirmed = await confirmAction({
      title: `Install Fugu on ${node.name}?`,
      description:
        "Tako installs two containers, Fugu and CrowdSec. This can take several minutes. They use memory all the time, even while no service uses them. CrowdSec is a third party. Its image and, once a day, its rules are downloaded from the internet, which shows CrowdSec the address of this server. Nothing about your visitors is sent. Requests that Fugu checks take a little longer.",
      warning: memoryWarning(node),
      label: "Install Fugu",
    })
    if (confirmed) change.mutate("install")
  }

  const working = change.isPending || fugu?.applying
  // An offline node cannot tell.
  const running = fugu?.installed && !fugu.error && node.agentConnected
  const status = !fugu
    ? "Loading..."
    : change.isPending
      ? change.variables === "install"
        ? "Installing..."
        : "Uninstalling..."
      : !fugu.installed
        ? "Not installed"
        : fugu.applying
          ? "Applying changes..."
          : fugu.error
            ? "Not working"
            : running
              ? "Running"
              : "Installed"

  return (
    <div className="tk-enter space-y-4 border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader
        title="Fugu"
        description="A web application firewall (WAF). Checks the requests to your services with CrowdSec and stops attacks."
        badge={
          <span className="rounded-sm bg-muted px-1.5 py-0.5 tk-label text-muted-foreground">
            Experimental
          </span>
        }
        action={
          fugu &&
          isAdminRole(currentUser.role) && (
            <Button
              type="button"
              size="sm"
              variant={fugu.installed ? "outline" : "default"}
              className={cn(
                "max-sm:min-h-11 max-sm:w-full",
                fugu.installed && "text-destructive hover:text-destructive"
              )}
              disabled={Boolean(working || obstacle)}
              onClick={() =>
                void (fugu.installed ? setUninstalling(true) : handleInstall())
              }
            >
              {fugu.installed ? "Uninstall Fugu" : "Install Fugu"}
            </Button>
          )
        }
      />

      <output className="flex items-center gap-2 text-sm text-foreground">
        {working || !fugu ? (
          <CircleNotchIcon
            aria-hidden="true"
            className="size-3.5 animate-spin text-muted-foreground"
          />
        ) : (
          <span
            className={cn(
              "size-2",
              running
                ? "bg-emerald-500"
                : fugu.installed && fugu.error
                  ? "bg-destructive"
                  : "bg-muted-foreground"
            )}
          />
        )}
        {status}
      </output>

      {running && fugu && <Usage usage={fugu.usage} />}

      {running && fugu && <Rules rules={fugu.rules} />}

      {running && !working && (
        <p className="text-xs text-muted-foreground">
          Turn it on for each service, in the Fugu tab of that service.
        </p>
      )}

      {obstacle && fugu && (
        <p className="text-xs text-muted-foreground">{obstacle}</p>
      )}

      {(change.error || fugu?.error) && !working && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {change.error?.message ?? fugu?.error}
        </p>
      )}

      {uninstalling && (
        <UninstallFuguDialog
          nodeName={node.name}
          onConfirm={change.mutate}
          onClose={() => setUninstalling(false)}
        />
      )}
    </div>
  )
}

function Rules({ rules }: Pick<FuguNode, "rules">) {
  if (!rules.checkedAt && !rules.error) return null
  return (
    <div className="space-y-1 text-xs">
      <p className="text-muted-foreground">
        {rules.checkedAt
          ? `Detection rules checked ${formatRelativeTime(rules.checkedAt).toLowerCase()}`
          : "Detection rules not updated yet"}
      </p>
      {rules.error && (
        <p role="alert" className="wrap-anywhere text-destructive">
          The last update failed, so the rules before it stay in use:{" "}
          {rules.error}
        </p>
      )}
    </div>
  )
}

function Usage({ usage }: Pick<FuguNode, "usage">) {
  const rows = [
    { name: "Fugu", now: usage.fugu },
    { name: "CrowdSec", now: usage.crowdsec },
  ]
  if (!rows.some(({ now }) => now)) return null

  return (
    <table className="w-full max-w-sm text-left text-[13px] tabular-nums">
      <thead className="text-xs text-muted-foreground">
        <tr>
          <th className="py-1 font-normal">Container</th>
          <th className="py-1 text-right font-normal">CPU</th>
          <th className="py-1 text-right font-normal">Memory</th>
        </tr>
      </thead>
      <tbody className="divide-y divide-border border-t border-border">
        {rows.map(({ name, now }) => (
          <tr key={name}>
            <th className="py-2 font-normal text-foreground">{name}</th>
            <td className="py-2 text-right text-foreground">
              {now ? `${now.cpuPercent}%` : "Unknown"}
            </td>
            <td className="py-2 text-right text-foreground">
              {now ? formatMemory(now.memoryUsedMb) : "Unknown"}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
