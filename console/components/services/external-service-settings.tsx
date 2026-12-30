"use client"

import * as React from "react"
import { CheckIcon, FloppyDiskIcon } from "@phosphor-icons/react"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { usePlatformData } from "@/context/platform-data-context"
import { failureMessage } from "@/lib/failure"
import { isAdminRole } from "@/lib/roles"
import { setServiceUpstream } from "@/services/services.service"
import type { ClusterNode, ProjectService } from "@/types/platform"

/** The name of an external service, its address and the node that sends visitors there. */
export function ExternalServiceSettings({
  service,
  nodes,
}: {
  service: ProjectService
  nodes: ClusterNode[]
}) {
  const id = React.useId()
  const { updateService, refresh, currentUser } = usePlatformData()
  const canRoute = isAdminRole(currentUser.role)
  const [name, setName] = React.useState(service.name)
  const [upstream, setUpstream] = React.useState(service.upstream ?? "")
  const [nodeId, setNodeId] = React.useState(service.targetNodeId)
  const [state, setState] = React.useState<"idle" | "saving" | "saved">("idle")
  const [problem, setProblem] = React.useState<string | null>(null)

  const renamed = name.trim() !== service.name
  const rerouted =
    upstream.trim() !== service.upstream || nodeId !== service.targetNodeId

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    setProblem(null)
    setState("saving")
    try {
      if (rerouted) {
        const { warning } = await setServiceUpstream(service.id, {
          upstream: upstream.trim(),
          nodeId,
        })
        if (warning) setProblem(warning)
      }
      if (renamed) await updateService(service.id, { name: name.trim() })
      await refresh()
      setState("saved")
    } catch (err) {
      setProblem(failureMessage("save the service", err))
      setState("idle")
    }
  }

  const edit = (change: () => void) => {
    change()
    setState("idle")
    setProblem(null)
  }

  return (
    <form
      noValidate
      onSubmit={(e) => void save(e)}
      className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        title="General service settings"
        description="Tako does not run this service. It sends the domains to the address."
      />

      <div className="grid gap-4 sm:grid-cols-2">
        <Field className="sm:col-span-2">
          <FieldLabel htmlFor={`${id}-name`} className="text-xs">
            Service name
          </FieldLabel>
          <Input
            id={`${id}-name`}
            value={name}
            onChange={(e) => edit(() => setName(e.target.value))}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-address`} className="text-xs">
            Address
          </FieldLabel>
          <Input
            id={`${id}-address`}
            value={upstream}
            disabled={!canRoute}
            autoComplete="off"
            onChange={(e) => edit(() => setUpstream(e.target.value))}
            className="font-mono"
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-node`} className="text-xs">
            Node
          </FieldLabel>
          <SearchableSelect
            id={`${id}-node`}
            value={nodeId}
            disabled={!canRoute}
            onChange={(value) => edit(() => setNodeId(value))}
            options={nodes
              .filter((n) => !n.draining || n.id === service.targetNodeId)
              .map((n) => ({
                value: n.id,
                label: n.name,
                description: n.publicIp,
              }))}
          />
        </Field>
      </div>

      {nodeId !== service.targetNodeId && (
        <p className="text-xs text-muted-foreground">
          Point the DNS of the domains to the new node too.
        </p>
      )}
      {problem && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {problem}
        </p>
      )}

      <div className="flex justify-end border-t border-border pt-4">
        <Button
          type="submit"
          disabled={
            state === "saving" || !name.trim() || (!renamed && !rerouted)
          }
        >
          {state === "saved" && !renamed && !rerouted ? (
            <CheckIcon />
          ) : (
            <FloppyDiskIcon />
          )}
          {state === "saving"
            ? "Saving..."
            : state === "saved" && !renamed && !rerouted
              ? "Saved"
              : "Save Changes"}
        </Button>
      </div>
    </form>
  )
}
