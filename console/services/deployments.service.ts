import { apiGet, apiPost, type ApiDeployment } from "@/lib/api"
import { adaptDeployment } from "@/lib/adapters"
import type { DeploymentLogEntry, DeploymentRecord } from "@/types/platform"

export const DEPLOYMENT_PAGE_SIZE = 20
export const RECENT_DEPLOYMENTS_PAGE_SIZE = 50

/** Newest first, without logs: those come with a single deployment. */
export async function getServiceDeployments(
  serviceId: string,
  page = 0
): Promise<DeploymentRecord[]> {
  const data = await apiGet<ApiDeployment[]>(
    `/deployments?serviceId=${encodeURIComponent(serviceId)}&limit=${DEPLOYMENT_PAGE_SIZE}&offset=${page * DEPLOYMENT_PAGE_SIZE}`
  )
  return data.map(adaptDeployment)
}

export async function getDeployment(
  deploymentId: string
): Promise<DeploymentRecord> {
  const data = await apiGet<ApiDeployment>(`/deployments/${deploymentId}`)
  return adaptDeployment(data)
}

export async function getDeploymentQueue(): Promise<DeploymentRecord[]> {
  const data = await apiGet<ApiDeployment[]>("/deployments/queue")
  return Array.isArray(data) ? data.map(adaptDeployment) : []
}

export async function getRecentDeployments(options?: {
  status?: string
  limit?: number
  offset?: number
}): Promise<DeploymentRecord[]> {
  const params = new URLSearchParams()
  if (options?.status && options.status !== "all") {
    params.set("status", options.status)
  }
  if (options?.limit) {
    params.set("limit", String(options.limit))
  }
  if (options?.offset) {
    params.set("offset", String(options.offset))
  }
  const qs = params.toString()
  const data = await apiGet<ApiDeployment[]>(
    `/deployments${qs ? `?${qs}` : ""}`
  )
  return Array.isArray(data) ? data.map(adaptDeployment) : []
}

export async function triggerDeploy(
  serviceId: string
): Promise<{ deploymentId: string; status: string }> {
  return apiPost(`/services/${serviceId}/deploy`, {})
}

export async function triggerRollback(deploymentId: string): Promise<void> {
  await apiPost(`/deployments/${deploymentId}/rollback`, {})
}

export async function cancelDeploy(
  deploymentId: string
): Promise<DeploymentRecord> {
  const res = await apiPost<ApiDeployment>(
    `/deployments/${encodeURIComponent(deploymentId)}/cancel`,
    {}
  )
  return adaptDeployment(res)
}

export async function getDeploymentLogs(
  deploymentId: string
): Promise<DeploymentLogEntry[]> {
  if (!deploymentId) return []
  try {
    const text = await apiGet<string>(
      `/deployments/${deploymentId}/logs/history`
    )
    const lines = String(text)
      .split("\n")
      .map((line) => line.trim())
      .filter(Boolean)

    return lines.map((line, index): DeploymentLogEntry => {
      let timestamp = ""
      let step = "Log"
      let msg = line
      const match = line.match(
        /^\[(\d{2}:\d{2}:\d{2})\]\s+\[([^\]]+)\]\s+([\s\S]*)$/
      )
      if (match) {
        timestamp = match[1]
        step = match[2]
        msg = match[3]
      }
      return {
        id: `${deploymentId}-log-${index}`,
        timestamp,
        level: /error|failed/i.test(msg)
          ? "error"
          : step === "Live"
            ? "success"
            : "info",
        step,
        message: msg.trim(),
      }
    })
  } catch {
    return []
  }
}

export async function getServiceLogs(
  serviceId: string,
  container?: string,
  tail = 100
): Promise<string> {
  const query = new URLSearchParams()
  if (container) query.set("containerName", container)
  query.set("tail", String(tail))

  const res = await apiGet<{ logs: string }>(
    `/services/${serviceId}/container-logs?${query.toString()}`
  )
  return res.logs || ""
}
