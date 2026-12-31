"use client"

import * as React from "react"
import { CircleNotchIcon } from "@phosphor-icons/react"

import { AddonUpdate } from "@/components/fugu/addon-update"
import { FuguUsageCharts } from "@/components/nodes/fugu-usage-charts"
import { UninstallFuguDialog } from "@/components/nodes/uninstall-fugu-dialog"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useChangeNodeFugu,
  useNodeFugu,
  useUpdateNodeFugu,
} from "@/hooks/use-fugu"
import { formatRelativeTime } from "@/lib/adapters"
import { confirmAction } from "@/lib/confirm"
import { describeApplying, describeHealth, memoryWarning } from "@/lib/fugu"
import { isAdminRole } from "@/lib/roles"
import { cn } from "@/lib/utils"
import type { FuguHealth, FuguNode } from "@/services/fugu.service"
import type { ClusterNode } from "@/types/platform"

const DOT: Record<FuguHealth, string> = {
  running: "bg-emerald-500",
  degraded: "bg-amber-500",
  engine_down: "bg-destructive",
  down: "bg-destructive",
}

export function NodeFuguTab({ node }: { node: ClusterNode }) {
  const { currentUser } = usePlatformData()
  const query = useNodeFugu(node.id)
  const change = useChangeNodeFugu(node.id)
  const update = useUpdateNodeFugu(node.id)
  const [uninstalling, setUninstalling] = React.useState(false)
  const fugu = query.data

  if (query.error && !fugu) {
    return <LoadError what="Fugu" query={query} />
  }

  // Why a change is not possible now.
  const obstacle = !node.agentConnected ? "This node is offline." : ""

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
        : describeApplying({ queued: false, removing: true })
      : !fugu.installed
        ? "Not installed"
        : fugu.applying
          ? describeApplying(fugu)
          : node.agentConnected
            ? describeHealth(fugu, new Date(query.dataUpdatedAt))
            : "Installed"

  return (
    <div className="tk-enter space-y-4 border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader
        title="Fugu WAF"
        description="A web application firewall. Checks the requests to your services with CrowdSec and stops attacks."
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
              disabled={Boolean(
                working || obstacle || update.isPending || fugu.update?.updating
              )}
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
              !fugu.installed || !node.agentConnected
                ? "bg-muted-foreground"
                : DOT[fugu.health ?? "running"]
            )}
          />
        )}
        {status}
      </output>

      {running && fugu.health === "degraded" && !working && (
        <p className="text-xs text-muted-foreground">
          CrowdSec was down and answers again.
        </p>
      )}

      {fugu?.installed && fugu.update && !change.isPending && (
        <AddonUpdate
          name="Fugu"
          update={fugu.update}
          change={update}
          interrupts="For some seconds, requests pass unchecked, or are refused where you chose that."
          canUpdate={
            isAdminRole(currentUser.role) && !fugu.applying && !obstacle
          }
        />
      )}

      {running && fugu && <FuguUsageCharts nodeId={node.id} now={fugu.usage} />}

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
