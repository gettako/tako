"use client"

import * as React from "react"
import { PencilSimpleIcon } from "@phosphor-icons/react"

import { LocationPinPicker } from "@/components/nodes/location-pin-picker"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useClearNodeLocation,
  useSetNodeLocation,
  useUpdateNode,
} from "@/hooks/use-nodes"
import { confirmAction } from "@/lib/confirm"
import { parseNodeLocation, type NodeLocationForm } from "@/lib/node-location"
import { cn } from "@/lib/utils"
import type { ClusterNode } from "@/types/platform"

const MAX_NAME = 64

function formFor(node: ClusterNode): NodeLocationForm {
  return {
    latitude:
      typeof node.location.lat === "number" && !node.location.automatic
        ? String(node.location.lat)
        : "",
    longitude:
      typeof node.location.lng === "number" && !node.location.automatic
        ? String(node.location.lng)
        : "",
    city: node.location.city ?? "",
  }
}

interface EditNodeDialogProps {
  node: ClusterNode
  open: boolean
  onOpenChange: (open: boolean) => void
}

/** The name of a node, and its place on the Live map. */
export function EditNodeDialog({
  node,
  open,
  onOpenChange,
}: EditNodeDialogProps) {
  const { refresh } = usePlatformData()
  const placed =
    typeof node.location.lat === "number" && !node.location.automatic
  const manual = placed || Boolean(node.location.city)
  const [name, setName] = React.useState(node.name)
  const [form, setForm] = React.useState<NodeLocationForm>(() => formFor(node))
  const [errors, setErrors] = React.useState<
    Partial<Record<keyof NodeLocationForm, string>>
  >({})
  const [submitError, setSubmitError] = React.useState<string | null>(null)
  const setLocation = useSetNodeLocation()
  const clearLocation = useClearNodeLocation()
  const rename = useUpdateNode()
  const isSaving = rename.isPending || setLocation.isPending
  const busy = isSaving || clearLocation.isPending

  // Start from the saved values each time the dialog opens.
  const [wasOpen, setWasOpen] = React.useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) {
      setName(node.name)
      setForm(formFor(node))
      setErrors({})
      setSubmitError(null)
    }
  }

  const update = (key: keyof NodeLocationForm, value: string) => {
    setForm((prev) => ({ ...prev, [key]: value }))
    setErrors((prev) => ({ ...prev, [key]: undefined }))
    setSubmitError(null)
  }

  const picked = (() => {
    const lat = Number(form.latitude.trim().replace(",", "."))
    const lng = Number(form.longitude.trim().replace(",", "."))
    return form.latitude.trim() !== "" &&
      form.longitude.trim() !== "" &&
      Number.isFinite(lat) &&
      Number.isFinite(lng)
      ? { lat, lng }
      : null
  })()

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    const parsed = parseNodeLocation(form)
    if (!parsed.ok) {
      setErrors(parsed.errors)
      return
    }
    // Only what changed: a new name must not fix a place that was found automatically.
    const saved = formFor(node)
    const isMoved = (["city", "latitude", "longitude"] as const).some(
      (key) => form[key] !== saved[key]
    )
    let renamed = false
    try {
      if (name.trim() !== node.name) {
        await rename.mutateAsync({
          id: node.id,
          updates: { name: name.trim() },
        })
        renamed = true
      }
      if (isMoved)
        await setLocation.mutateAsync({
          id: node.id,
          city: parsed.city,
          ...(parsed.latitude !== null && parsed.longitude !== null
            ? { latitude: parsed.latitude, longitude: parsed.longitude }
            : {}),
        })
      await refresh()
      onOpenChange(false)
    } catch (err) {
      const reason = err instanceof Error ? err.message : "Could not save"
      setSubmitError(
        renamed ? `The name is saved, the place is not: ${reason}` : reason
      )
    }
  }

  const remove = async () => {
    const confirmed = await confirmAction({
      title: `Reset the location of ${node.name}?`,
      description: "The place and position you set are deleted.",
      label: "Reset location",
      destructive: true,
    })
    if (!confirmed) return
    try {
      await clearLocation.mutateAsync(node.id)
      setForm({ city: "", latitude: "", longitude: "" })
      setErrors({})
      await refresh()
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : "Could not remove")
    }
  }

  const fields = [
    ["city", "Place", "Sydney office"],
    ["latitude", "Latitude", "-2.2136"],
    ["longitude", "Longitude", "113.9213"],
  ] as const

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <form onSubmit={save} noValidate className="space-y-4">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <PencilSimpleIcon className="size-4 shrink-0 text-primary" />
              <span className="min-w-0 break-words">Edit node</span>
            </DialogTitle>
          </DialogHeader>

          <label className="block text-xs">
            <span className="font-medium text-foreground">Name</span>
            <Input
              value={name}
              onChange={(e) => {
                setName(e.target.value)
                setSubmitError(null)
              }}
              placeholder={node.hostname || node.id}
              maxLength={MAX_NAME}
              disabled={busy}
              className="mt-1"
            />
            {node.hostname && (
              <span className="mt-1 block text-muted-foreground">
                Leave it empty to show the hostname.
              </span>
            )}
          </label>

          <LocationPinPicker
            value={picked}
            disabled={busy}
            onChange={({ lat, lng }) => {
              setForm((prev) => ({
                ...prev,
                latitude: String(lat),
                longitude: String(lng),
              }))
              setErrors((prev) => ({
                ...prev,
                latitude: undefined,
                longitude: undefined,
              }))
            }}
          />

          <div className="grid gap-3 sm:grid-cols-2">
            {fields.map(([key, label, placeholder]) => (
              <label
                key={key}
                className={cn(
                  "block text-xs",
                  key === "city" && "sm:col-span-2"
                )}
              >
                <span className="font-medium text-foreground">{label}</span>
                <Input
                  value={form[key]}
                  onChange={(e) => update(key, e.target.value)}
                  placeholder={placeholder}
                  disabled={busy}
                  inputMode={key === "city" ? "text" : "decimal"}
                  aria-invalid={Boolean(errors[key])}
                  className={cn(
                    "mt-1",
                    key !== "city" && "font-mono",
                    errors[key] && "border-destructive"
                  )}
                />
                {errors[key] && (
                  <span role="alert" className="mt-1 block text-destructive">
                    {errors[key]}
                  </span>
                )}
              </label>
            ))}
          </div>

          {submitError && (
            <p role="alert" className="text-xs text-destructive">
              {submitError}
            </p>
          )}

          <DialogFooter className="sm:justify-between">
            {manual ? (
              <Button
                type="button"
                variant="outline"

                onClick={remove}
                disabled={busy}
              >
                Reset to automatic
              </Button>
            ) : (
              <span className="max-sm:hidden" />
            )}
            <Button type="submit" disabled={busy}>
              {isSaving ? "Saving..." : "Save"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
