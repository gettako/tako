"use client"

import * as React from "react"
import { Field, FieldLabel } from "@/components/ui/field"
import { GaugeIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { useDeployLimits, useSetDeployLimits } from "@/hooks/use-nodes"
import type { DeployLimits } from "@/services/nodes.service"
import type { ClusterNode } from "@/types/platform"

const FIELDS: { key: keyof DeployLimits; label: string }[] = [
  { key: "minFreeDiskMb", label: "Free disk (MB)" },
  { key: "minFreeMemoryMb", label: "Free memory with swap (MB)" },
]

/** What a node needs free for a deployment to start. */
export function DeployLimitsDialog({
  node,
  open,
  onOpenChange,
}: {
  node: ClusterNode
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const saved = useDeployLimits(node.id, open)
  const save = useSetDeployLimits(node.id)
  const [edits, setEdits] = React.useState<
    Partial<Record<keyof DeployLimits, string>>
  >({})

  const change = (next: boolean) => {
    if (!next) {
      setEdits({})
      save.reset()
    }
    onOpenChange(next)
  }
  const value = (key: keyof DeployLimits) =>
    edits[key] ?? String(saved.data?.[key] ?? "")
  const valid = FIELDS.every(({ key }) => /^\d+$/.test(value(key).trim()))
  const error = save.error ?? saved.error

  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    save.mutate(
      {
        minFreeDiskMb: Number(value("minFreeDiskMb")),
        minFreeMemoryMb: Number(value("minFreeMemoryMb")),
      },
      { onSuccess: () => change(false) }
    )
  }

  return (
    <Dialog open={open} onOpenChange={change}>
      <DialogContent>
        <form onSubmit={submit} noValidate className="space-y-4">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <GaugeIcon className="size-4 shrink-0 text-primary" />
              Deploy Limits
            </DialogTitle>
          </DialogHeader>
          <p className="text-xs text-muted-foreground">
            A deployment does not start on this node with less than this. 0 is
            no limit.
          </p>
          {FIELDS.map(({ key, label }) => (
            <Field key={key}>
              <FieldLabel htmlFor={`limit-${key}`} className="text-xs">
                {label}
              </FieldLabel>
              <Input
                id={`limit-${key}`}
                inputMode="numeric"
                value={value(key)}
                onChange={(e) => setEdits({ ...edits, [key]: e.target.value })}
                disabled={!saved.data || save.isPending}
              />
            </Field>
          ))}
          {error && (
            <p role="alert" className="text-xs text-destructive">
              {error.message}
            </p>
          )}
          <DialogFooter>
            <Button
              type="submit"

              disabled={!saved.data || !valid || save.isPending}
            >
              {save.isPending ? "Saving..." : "Save"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
