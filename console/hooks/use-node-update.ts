"use client"

import * as React from "react"

import { useOtaRun } from "@/hooks/use-settings"
import { ApiError } from "@/lib/api"
import { startOta } from "@/services/settings.service"

/**
 * Updates single nodes through the same checked, rolling-back update as the whole cluster, and
 * shows the running update whoever started it.
 */
export function useNodeUpdate() {
  const { run, running, reconnecting, setRun } = useOtaRun()
  const [error, setError] = React.useState("")
  // A finished run is shown only when this page saw it running, until it is dismissed.
  const [shownId, setShownId] = React.useState<string | null>(null)
  if (run && running && shownId !== run.id) setShownId(run.id)

  const start = async (nodeId: string) => {
    setError("")
    try {
      await setRun(await startOta([nodeId]))
    } catch (e) {
      setError(
        e instanceof ApiError ? e.message : "Could not start the update."
      )
      // Rethrow so callers do not show a success check for an update that never started.
      throw e
    }
  }

  const busyIds = running
    ? (run?.nodes ?? [])
        .filter((n) => n.state === "pending" || n.state === "updating")
        .map((n) => n.nodeId)
    : []

  return {
    run: run && run.id === shownId ? run : null,
    error,
    reconnecting,
    busyIds,
    start,
    dismiss: () => {
      setShownId(null)
      setError("")
    },
  }
}
