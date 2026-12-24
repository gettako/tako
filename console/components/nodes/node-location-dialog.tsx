"use client"

import * as React from "react"
import { MapPinIcon } from "@phosphor-icons/react"

import { LocationPinPicker } from "@/components/nodes/location-pin-picker"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { usePlatformData } from "@/context/platform-data-context"
import { useClearNodeLocation, useSetNodeLocation } from "@/hooks/use-nodes"
import { confirmAction } from "@/lib/confirm"
import { parseNodeLocation, type NodeLocationForm } from "@/lib/node-location"
import { cn } from "@/lib/utils"
import type { ClusterNode } from "@/types/platform"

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

interface NodeLocationDialogProps {
  node: ClusterNode
  open: boolean
  onOpenChange: (open: boolean) => void
}

/** Name and position of a node on the Live map. Nothing is looked up. */
export function NodeLocationDialog({
  node,
  open,
  onOpenChange,
}: NodeLocationDialogProps) {
  const { refresh } = usePlatformData()
  const placed =
    typeof node.location.lat === "number" && !node.location.automatic
  const manual = placed || Boolean(node.location.city)
  const [form, setForm] = React.useState<NodeLocationForm>(() => formFor(node))
  const [errors, setErrors] = React.useState<
    Partial<Record<keyof NodeLocationForm, string>>
  >({})
  const [submitError, setSubmitError] = React.useState<string | null>(null)
  const setLocation = useSetNodeLocation()
  const clearLocation = useClearNodeLocation()
  const busy = setLocation.isPending || clearLocation.isPending

  // Start from the saved values each time the dialog opens.
  const [wasOpen, setWasOpen] = React.useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) {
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
    try {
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
      setSubmitError(err instanceof Error ? err.message : "Could not save")
    }
  }

  const remove = async () => {
    const confirmed = await confirmAction({
      title: `Reset the location of ${node.name}?`,
      description: "The label and position you set are deleted.",
      label: "Reset location",
      destructive: true,
    })
    if (!confirmed) return
    try {
      await clearLocation.mutateAsync(node.id)
      await refresh()
      onOpenChange(false)
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : "Could not remove")
    }
  }

  const fields = [
    ["city", "Label on the map", node.name],
    ["latitude", "Latitude", "-2.2136"],
    ["longitude", "Longitude", "113.9213"],
  ] as const

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-lg">
        <form onSubmit={save} noValidate className="space-y-4">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <MapPinIcon className="size-4 shrink-0 text-primary" />
              <span className="min-w-0 break-words">
                Map label and location
              </span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              The label is the name shown for {node.name} on the Live map. Until
              you place it, the pin sits at the country of the node's public IP,
              looked up on this server.
            </DialogDescription>
          </DialogHeader>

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
                size="sm"
                onClick={remove}
                disabled={busy}
              >
                Reset to automatic
              </Button>
            ) : (
              <span />
            )}
            <div className="flex gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => onOpenChange(false)}
              >
                Cancel
              </Button>
              <Button type="submit" size="sm" disabled={busy}>
                {setLocation.isPending ? "Saving..." : "Save"}
              </Button>
            </div>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
