"use client"

import * as React from "react"
import Link from "next/link"
import { MapPin } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { usePlatformData } from "@/context/platform-data-context"
import { useClearNodeLocation, useSetNodeLocation } from "@/hooks/use-nodes"
import { parseNodeLocation, type NodeLocationForm } from "@/lib/node-location"
import { cn } from "@/lib/utils"
import { USER_ROLE, type ClusterNode } from "@/types/platform"

function formFor(node: ClusterNode): NodeLocationForm {
  return {
    latitude:
      typeof node.location.lat === "number" ? String(node.location.lat) : "",
    longitude:
      typeof node.location.lng === "number" ? String(node.location.lng) : "",
    city: node.location.city ?? "",
  }
}

/** Where the node sits on the Live map. Set by hand; nothing is looked up. */
export function NodeLocationCard({ node }: { node: ClusterNode }) {
  const { currentUser, refresh } = usePlatformData()
  const canEdit =
    currentUser.role === USER_ROLE.ADMIN || currentUser.role === USER_ROLE.OWNER
  const placed = typeof node.location.lat === "number"

  const [form, setForm] = React.useState<NodeLocationForm>(() => formFor(node))
  const [errors, setErrors] = React.useState<
    Partial<Record<keyof NodeLocationForm, string>>
  >({})
  const [submitError, setSubmitError] = React.useState<string | null>(null)
  const setLocation = useSetNodeLocation()
  const clearLocation = useClearNodeLocation()
  const busy = setLocation.isPending || clearLocation.isPending

  // Follow the node when it moves from somewhere else, for example by dragging
  // its pin on the Live map.
  const lastSeen = `${node.location.lat}|${node.location.lng}|${node.location.city}`
  const [seen, setSeen] = React.useState(lastSeen)
  if (seen !== lastSeen) {
    setSeen(lastSeen)
    setForm(formFor(node))
    setErrors({})
  }

  const update = (key: keyof NodeLocationForm, value: string) => {
    setForm((prev) => ({ ...prev, [key]: value }))
    setErrors((prev) => ({ ...prev, [key]: undefined }))
    setSubmitError(null)
  }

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
        latitude: parsed.latitude,
        longitude: parsed.longitude,
        city: parsed.city,
      })
      await refresh()
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : "Could not save")
    }
  }

  const remove = async () => {
    try {
      await clearLocation.mutateAsync(node.id)
      await refresh()
      setForm({ latitude: "", longitude: "", city: "" })
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : "Could not remove")
    }
  }

  return (
    <form
      onSubmit={save}
      noValidate
      className="rounded-lg border border-border bg-card p-4 shadow-xs"
    >
      <div className="flex items-center justify-between text-xs text-muted-foreground">
        <span className="font-medium text-foreground">Map location</span>
        <MapPin className="size-4 text-primary" />
      </div>
      <p className="mt-1 text-xs text-muted-foreground">
        {placed
          ? "Shown on the Live map at this position."
          : "Not on the map yet. Tako does not guess from the IP address."}{" "}
        {canEdit && (
          <>
            You can also drag the pin on the{" "}
            <Link href="/live?from=nodes" className="underline">
              Live map
            </Link>
            .
          </>
        )}
      </p>

      <div className="mt-3 grid gap-3 sm:grid-cols-3">
        {(
          [
            ["latitude", "Latitude", "-2.2136"],
            ["longitude", "Longitude", "113.9213"],
            ["city", "City (optional)", "Palangka Raya"],
          ] as const
        ).map(([key, label, placeholder]) => (
          <label key={key} className="block text-xs">
            <span className="font-medium text-foreground">{label}</span>
            <Input
              value={form[key]}
              onChange={(e) => update(key, e.target.value)}
              placeholder={placeholder}
              disabled={!canEdit || busy}
              inputMode={key === "city" ? "text" : "decimal"}
              aria-invalid={Boolean(errors[key])}
              className={cn(
                "mt-1 font-mono",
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
        <p role="alert" className="mt-2 text-xs text-destructive">
          {submitError}
        </p>
      )}

      {canEdit && (
        <div className="mt-3 flex items-center gap-2">
          <Button type="submit" size="sm" disabled={busy}>
            {setLocation.isPending ? "Saving..." : "Save location"}
          </Button>
          {placed && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={remove}
              disabled={busy}
            >
              Remove from map
            </Button>
          )}
        </div>
      )}
    </form>
  )
}
