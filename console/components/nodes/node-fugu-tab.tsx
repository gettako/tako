"use client"

import { CircleNotchIcon } from "@phosphor-icons/react"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import { useChangeNodeFugu, useNodeFugu } from "@/hooks/use-fugu"
import { confirmAction } from "@/lib/confirm"
import { blocksNewDomains } from "@/lib/ingress"
import { isAdminRole } from "@/lib/roles"
import { cn } from "@/lib/utils"
import type { ClusterNode } from "@/types/platform"

export function NodeFuguTab({ node }: { node: ClusterNode }) {
  const { currentUser } = usePlatformData()
  const query = useNodeFugu(node.id)
  const change = useChangeNodeFugu(node.id)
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
        "Tako downloads and starts two containers, Fugu and CrowdSec. They use memory all the time, even while no service uses them. CrowdSec downloads its rules from the internet.",
      label: "Install Fugu",
    })
    if (confirmed) change.mutate(true)
  }

  const handleRemove = async () => {
    const confirmed = await confirmAction({
      title: `Remove Fugu from ${node.name}?`,
      description:
        "The services stay online, but their requests are no longer checked. Their Fugu settings are kept.",
      label: "Remove Fugu",
      destructive: true,
    })
    if (confirmed) change.mutate(false)
  }

  const working = change.isPending || fugu?.applying
  // An offline node cannot tell.
  const running = fugu?.installed && !fugu.error && node.agentConnected
  const status = !fugu
    ? "Loading..."
    : change.isPending
      ? change.variables
        ? "Installing..."
        : "Removing..."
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
        description="Checks the requests to your services with CrowdSec and stops attacks."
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
                void (fugu.installed ? handleRemove() : handleInstall())
              }
            >
              {fugu.installed ? "Remove Fugu" : "Install Fugu"}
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
    </div>
  )
}
