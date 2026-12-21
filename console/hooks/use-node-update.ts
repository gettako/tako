"use client"

import * as React from "react"

import { ApiError, type ApiOtaRun } from "@/lib/api"
import { isOtaRunning } from "@/lib/ota"
import { getOtaRun, startOta } from "@/services/settings.service"

/**
 * Updates single nodes through the same checked, rolling-back update as the whole cluster, and
 * follows the run it starts. The control plane restarts during the master's step, so a failed
 * poll then is reported as reconnecting, not as an error.
 */
export function useNodeUpdate() {
  const [run, setRun] = React.useState<ApiOtaRun | null>(null)
  const [error, setError] = React.useState("")
  const [reconnecting, setReconnecting] = React.useState(false)
  const following = isOtaRunning(run)

  React.useEffect(() => {
    if (!following) return
    let cancelled = false
    const timer = setInterval(async () => {
      try {
        const next = await getOtaRun()
        if (cancelled) return
        setRun(next)
        setReconnecting(false)
      } catch {
        if (!cancelled) setReconnecting(true)
      }
    }, 3000)
    return () => {
      cancelled = true
      clearInterval(timer)
    }
  }, [following])

  const start = React.useCallback(async (nodeId: string) => {
    setError("")
    try {
      setRun(await startOta([nodeId]))
    } catch (e) {
      setError(
        e instanceof ApiError ? e.message : "Could not start the update."
      )
      // Rethrow so callers do not show a success check for an update that never started.
      throw e
    }
  }, [])

  const busyIds = following
    ? (run?.nodes ?? [])
        .filter((n) => n.state === "pending" || n.state === "updating")
        .map((n) => n.nodeId)
    : []

  return {
    run,
    error,
    reconnecting,
    busyIds,
    start,
    dismiss: () => {
      setRun(null)
      setError("")
    },
  }
}
