import { apiGet, apiPost } from "@/lib/api"

export interface DeployKey {
  /** As it goes into the settings of the repository. */
  publicKey: string
  createdAt: string
}

const path = (serviceId: string) =>
  `/services/${encodeURIComponent(serviceId)}/deploy-key`

export const getDeployKey = (serviceId: string) =>
  apiGet<{ key: DeployKey | null }>(path(serviceId))

export const createDeployKey = (serviceId: string) =>
  apiPost<{ key: DeployKey | null }>(path(serviceId))
